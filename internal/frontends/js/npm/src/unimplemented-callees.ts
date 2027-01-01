/**
 * The members read where code the target cannot see receives a value of a target type. An
 * object literal argument of a call or a `new` whose callee has no implementation in the
 * target has every member of the parameter type it is checked against read, nested
 * literals included. An `as` expression over an object no file of the project declares, and
 * a `new` through an unimplemented construct signature, hand the target a value the
 * outside code holds, so every member of the type it is given is read. A class the target
 * writes makes its own values, its constructor inherited from outside or not.
 */

import {
  isArrowFunction,
  isAsExpression,
  isCallExpression,
  isClassDeclaration,
  isClassExpression,
  isFunctionDeclaration,
  isFunctionExpression,
  isHeritageClause,
  isIdentifier,
  isMethodDeclaration,
  isNewExpression,
  isObjectLiteralExpression,
  isParameterDeclaration,
  isParenthesizedExpression,
  isPropertyAccessExpression,
  isPropertyAssignment,
  isPropertyDeclaration,
  isSatisfiesExpression,
  isTypeReferenceNode,
  isVariableDeclaration,
  NodeFlags,
  type CallExpression,
  type Expression,
  type NewExpression,
  type Node,
  type ObjectLiteralExpression,
  type ParameterDeclaration,
  type SourceFile,
} from "@typescript/native/ast";
import { SymbolFlags, type Symbol as TSSymbol, type Type } from "@typescript/native/sync";
import type { Read, ReadRule } from "./references/read-rule.ts";
import { canonicalDeclarations } from "./canonical-order.ts";

/** One call or construction passing an object literal, and the declaration that writes it. */
interface Passing {
  readonly file: SourceFile;
  readonly from: string;
  readonly call: CallExpression | NewExpression;
}

/** A node where an outside value takes a type of the target, and the declaration that writes it. */
interface HandedOver {
  readonly file: SourceFile;
  readonly from: string;
  readonly node: Expression;
}

/** The value an `as` expression asserts a type of, through every `as` and parenthesis around it. */
function castOperand(node: Expression): Expression {
  let at = node;
  while (isAsExpression(at) || isParenthesizedExpression(at)) {
    at = at.expression;
  }
  return at;
}

/** Whether a declaration node carries a body of statements or an expression. */
function hasBody(node: Node): boolean {
  return (node as { readonly body?: Node }).body !== undefined;
}

function isFunctionLike(node: Node | undefined): boolean {
  return (
    node !== undefined &&
    (isArrowFunction(node) ||
      isFunctionExpression(node) ||
      isFunctionDeclaration(node) ||
      isClassExpression(node))
  );
}

/** The name a declaration is declared under, where it has one an identifier spells. */
function nameOf(node: Node): string | undefined {
  const name = (node as { readonly name?: Node }).name;
  return name !== undefined && isIdentifier(name) ? name.text : undefined;
}

/**
 * Whether an overload signature has its implementation beside it: a declaration of the same
 * name and kind, in the same statement list or class body, that carries a body.
 */
function overloadImplemented(node: Node): boolean {
  if (!isFunctionDeclaration(node) && !isMethodDeclaration(node)) {
    return false;
  }
  const name = nameOf(node);
  let implemented = false;
  node.parent.forEachChild((sibling) => {
    implemented ||= sibling.kind === node.kind && nameOf(sibling) === name && hasBody(sibling);
  });
  return implemented;
}

/** Every object literal one argument holds, the argument itself included, through nested property values. */
function literalsOf(argument: Expression): readonly ObjectLiteralExpression[] {
  if (!isObjectLiteralExpression(argument)) {
    return [];
  }
  return [
    argument,
    ...argument.properties.flatMap((property) =>
      isPropertyAssignment(property) ? literalsOf(property.initializer) : [],
    ),
  ];
}

/**
 * The reads the object-literal arguments of a side's files make of the members of the types
 * they are checked against, where the callee has no implementation in the target, and the
 * reads of every member of each target type an outside value is handed over as.
 */
export const unimplementedCallees: ReadRule = {
  start() {
    const passing: Passing[] = [];
    const implementing: Node[] = [];
    const asserted: (HandedOver & { readonly operand: Expression })[] = [];
    const constructed: Passing[] = [];
    const handing: (CallExpression | NewExpression)[] = [];
    return {
      visit(node, { file, from }) {
        if (
          (isCallExpression(node) || isNewExpression(node)) &&
          (node.arguments ?? []).some((argument) => isObjectLiteralExpression(argument))
        ) {
          passing.push({ file, from, call: node });
        }
        if (isNewExpression(node)) {
          constructed.push({ file, from, call: node });
        }
        if (
          (isCallExpression(node) || isNewExpression(node)) &&
          (node.arguments ?? []).some(
            (argument) => isFunctionLike(argument) || isIdentifier(argument),
          )
        ) {
          handing.push(node);
        }
        if (isAsExpression(node) && !isAsExpression(node.parent)) {
          asserted.push({ file, from, node, operand: castOperand(node) });
        }
        if (isClassDeclaration(node) || isClassExpression(node)) {
          for (const clause of node.heritageClauses ?? []) {
            if (isHeritageClause(clause)) {
              implementing.push(
                ...clause.types.map((one) =>
                  isTypeReferenceNode(one) ? one.typeName : one.expression,
                ),
              );
            }
          }
        }
        // An object literal typed as an interface implements that interface's methods.
        if (
          isVariableDeclaration(node) &&
          node.type !== undefined &&
          isTypeReferenceNode(node.type) &&
          node.initializer !== undefined &&
          isObjectLiteralExpression(node.initializer)
        ) {
          implementing.push(node.type.typeName);
        }
        if (
          (isSatisfiesExpression(node) || isAsExpression(node)) &&
          isObjectLiteralExpression(node.expression) &&
          isTypeReferenceNode(node.type)
        ) {
          implementing.push(node.type.typeName);
        }
      },
      reads({ project, chains }) {
        const queries = project.queries;
        const own = project.ownPaths();
        const found: Read[] = [];
        if (passing.length === 0 && asserted.length === 0 && constructed.length === 0) {
          return found;
        }

        const resolved = (symbol: TSSymbol | undefined): TSSymbol | undefined =>
          symbol === undefined || (symbol.flags & SymbolFlags.Alias) === 0
            ? symbol
            : queries.aliased(symbol);
        const declarationsOf = (symbol: TSSymbol | undefined): readonly Node[] =>
          canonicalDeclarations(symbol).flatMap((handle) => {
            const node = project.declarationAt(handle)?.node;
            return node === undefined ? [] : [node];
          });

        const implemented = new Set<Node>(
          queries.symbolsAt(implementing).flatMap((symbol) => declarationsOf(resolved(symbol))),
        );

        /** Whether a declaration is a function or a class of the target, or a variable or property it initializes. */
        const ownFunction = (node: Node): boolean =>
          own.has(node.getSourceFile().fileName) &&
          (isFunctionLike(node) ||
            ((isVariableDeclaration(node) ||
              isPropertyAssignment(node) ||
              isPropertyDeclaration(node)) &&
              isFunctionLike(node.initializer)));

        /**
         * Whether a function or a class of the target reaches one parameter of a function of the
         * target, passed for it by a call that names the function. A call through another name
         * is not followed, so its callee keeps no implementation and its literal reads more.
         */
        const reachedParameters = new Map<ParameterDeclaration, boolean>();
        const parameterReached = (parameter: ParameterDeclaration): boolean => {
          const known = reachedParameters.get(parameter);
          if (known !== undefined) {
            return known;
          }
          const fn = parameter.parent;
          const fnName =
            nameOf(fn) ?? (isVariableDeclaration(fn.parent) ? nameOf(fn.parent) : undefined);
          const at =
            (fn as { readonly parameters?: readonly Node[] }).parameters?.indexOf(parameter) ?? -1;
          const passed = handing.flatMap((call) => {
            const callee = call.expression;
            const name = isPropertyAccessExpression(callee) ? callee.name : callee;
            if (fnName === undefined || !isIdentifier(name) || name.text !== fnName) {
              return [];
            }
            const handle = queries.resolvedSignature(call)?.declaration;
            const argument =
              handle === undefined || project.declarationAt(handle)?.node !== fn
                ? undefined
                : (call.arguments ?? [])[at];
            return argument === undefined || at < 0 ? [] : [argument];
          });
          const named = passed.filter((argument) => isIdentifier(argument));
          const reached =
            passed.some((argument) => isFunctionLike(argument)) ||
            queries
              .symbolsAt(named)
              .some((symbol) => declarationsOf(resolved(symbol)).some((node) => ownFunction(node)));
          reachedParameters.set(parameter, reached);
          return reached;
        };

        /** Whether some function, class or object literal of the target stands for a signature. */
        const standsFor = (passed: Passing): boolean => {
          const handle = queries.resolvedSignature(passed.call)?.declaration;
          const declaration =
            handle === undefined ? undefined : project.declarationAt(handle)?.node;
          if (declaration === undefined) {
            return true;
          }
          if (hasBody(declaration) || overloadImplemented(declaration)) {
            return own.has(handle?.path ?? "");
          }
          const holder = declaration.parent as Node | undefined;
          if (holder !== undefined && implemented.has(holder)) {
            return true;
          }
          const callee = passed.call.expression;
          const name = isPropertyAccessExpression(callee) ? callee.name : callee;
          const [named] = queries.symbolsAt([name]);
          return declarationsOf(resolved(named)).some((node) =>
            isParameterDeclaration(node)
              ? own.has(node.getSourceFile().fileName) && parameterReached(node)
              : ownFunction(node) && !isFunctionLike(node),
          );
        };

        const literals: { readonly passed: Passing; readonly literal: ObjectLiteralExpression }[] =
          [];
        for (const passed of passing) {
          if (standsFor(passed)) {
            continue;
          }
          for (const argument of passed.call.arguments ?? []) {
            literals.push(...literalsOf(argument).map((literal) => ({ passed, literal })));
          }
        }
        const contexts = queries.contextualTypes(literals.map((one) => one.literal));

        literals.forEach(({ passed, literal }, at) => {
          const context = contexts[at];
          if (context === undefined) {
            return;
          }
          for (const part of queries.constituents(context)) {
            for (const property of queries.propertiesOf(part)) {
              for (const to of chains.declarationsOf(property)) {
                found.push({
                  from: passed.from,
                  to,
                  file: passed.file,
                  at: literal,
                  use: "read",
                  via: "contextual",
                });
              }
            }
          }
        });
        handedOver();
        return found;

        /** Whether a type is an object no file of the project declares, a platform object's among them. */
        function outsideValue(type: Type): boolean {
          if (!type.isObjectType()) {
            return false;
          }
          return (
            queries.symbolOfType(type)?.declarations.every((handle) => !own.has(handle.path)) ===
            true
          );
        }

        /** Whether a type is an object type a file of the project declares. */
        function ownObject(type: Type | undefined): type is Type {
          if (!type?.isObjectType()) {
            return false;
          }
          return (
            queries.symbolOfType(type)?.declarations.some((handle) => own.has(handle.path)) === true
          );
        }

        /** Whether `new` is called on a class a file of the project writes, whoever wrote its constructor. */
        function madeHere(type: Type | undefined): boolean {
          const symbol = type === undefined ? undefined : queries.symbolOfType(type);
          return declarationsOf(symbol).some(
            (node) =>
              (isClassDeclaration(node) || isClassExpression(node)) &&
              own.has(node.getSourceFile().fileName) &&
              (node.flags & NodeFlags.Ambient) === 0,
          );
        }

        /** The reads of every member of each target type an outside value is handed over as. */
        function handedOver(): void {
          const operandTypes = queries.typesAt(asserted.map((one) => one.operand));
          const fromCasts: HandedOver[] = asserted.filter((_one, at) => {
            const type = operandTypes[at];
            return type !== undefined && outsideValue(type);
          });
          const newTypes = queries.typesAt(constructed.map((one) => one.call));
          const classTypes = queries.typesAt(constructed.map((one) => one.call.expression));
          // A construct signature whose declared result is one of its type parameters names no
          // type the target declares, so only a result the signature itself names is handed over.
          const fromConstructors: HandedOver[] = constructed
            .filter((one, at) => {
              if (!ownObject(newTypes[at]) || madeHere(classTypes[at]) || standsFor(one)) {
                return false;
              }
              const signature = queries.resolvedSignature(one.call);
              const result = signature === undefined ? undefined : queries.returnTypeOf(signature);
              return result !== undefined && !result.isTypeParameter();
            })
            .map((one) => ({ file: one.file, from: one.from, node: one.call }));
          const handed = [...fromCasts, ...fromConstructors];
          const types = queries.typesAt(handed.map((one) => one.node));
          handed.forEach((one, at) => {
            const type = types[at];
            if (type === undefined) {
              return;
            }
            for (const part of queries.constituents(type)) {
              if (!ownObject(part)) {
                continue;
              }
              for (const property of queries.propertiesOf(part)) {
                for (const to of chains.declarationsOf(property)) {
                  found.push({
                    from: one.from,
                    to,
                    file: one.file,
                    at: one.node,
                    use: "read",
                    via: "contextual",
                  });
                }
              }
            }
          });
        }
      },
    };
  },
};
