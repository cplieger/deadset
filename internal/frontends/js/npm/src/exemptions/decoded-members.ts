/**
 * The data members a project's production code fills out of the analysis's sight: by a
 * decode outside it, and by a value whose maker it cannot see.
 */

import {
  isArrowFunction,
  isAsExpression,
  isAwaitExpression,
  isCallExpression,
  isElementAccessExpression,
  isExpressionStatement,
  isFunctionExpression,
  isFunctionLikeDeclaration,
  isIdentifier,
  isNonNullExpression,
  isParenthesizedExpression,
  isPropertyAccessExpression,
  isReturnStatement,
  isSatisfiesExpression,
  isSourceFile,
  isTypeAssertion,
  NodeFlags,
  type CallExpression,
  type Expression,
  type Node,
  type SourceFile,
} from "@typescript/native/ast";
import { SignatureKind, SymbolFlags, type Type } from "@typescript/native/sync";
import { aliasChains } from "../alias-chain.ts";
import { classMembers, typesAt } from "../class-members.ts";
import type { Inventory } from "../inventory.ts";
import { keyName } from "../property-keys.ts";
import type { ProjectView } from "../session.ts";
import { ERASED, valueReach, type ValueReach } from "./value-reach.ts";

/** The standard library's promise types, whose value is their one type argument. */
const PROMISES: ReadonlySet<string> = new Set(["Promise", "PromiseLike"]);

/**
 * The data members a generic declared outside the analysis fills in `files`, which it may
 * read, and those of a value a call or a property types `any` or `unknown`, whose maker
 * the analysis cannot see; the values of the standard library's `JSON.parse` are neither.
 * A generic outside the analysis, only ambient, or reading a value {@link madeTypes} finds
 * untyped as its own type parameter, fills what a type parameter no parameter names binds
 * where the awaited result holds it in data members, not only naming it as a store's
 * methods do: no argument hands the value over, so it is filled out of sight and may be
 * read.
 */
export function decodedMembers<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  files: readonly SourceFile[],
  consumers: readonly string[],
): readonly string[] {
  const { queries } = project;
  const own = project.ownPaths();
  const inAnalysis = (path: string): boolean =>
    own.has(path) || consumers.some((root) => path === root || path.startsWith(`${root}/`));
  const calls: CallExpression[] = [];
  const untyped: Expression[] = [];
  const noteRead = (node: Expression): void => {
    const at = readAs(node);
    if (at.tops.length > 0 || at.asserted.length > 0) {
      untyped.push(node);
    }
  };
  const visit = (node: Node): void => {
    if (isCallExpression(node)) {
      calls.push(node);
      noteRead(node);
    } else if (isPropertyAccessExpression(node) || isElementAccessExpression(node)) {
      noteRead(node);
    }
    node.forEachChild(visit);
  };
  for (const file of files) {
    file.forEachChild(visit);
  }
  let reach: ValueReach | undefined;
  const reachOf = (): ValueReach => (reach ??= valueReach(project, held));
  const made = madeTypes(project, untyped);
  // A generic of the analysis that reads an untyped value as its own type parameter is a
  // client of what made the value, and fills what that parameter binds as an outside one does.
  const clients = new Set(made.flatMap((type) => (type.isTypeParameter() ? [type.id] : [])));
  const filled: { readonly carried: Type; readonly types: readonly Type[] }[] = [];
  const resolved = queries.resolvedSignatures(calls);
  for (const signature of resolved) {
    const declared = signature?.target === undefined ? undefined : queries.genericOf(signature);
    const declaration = declared?.declaration;
    const generic = declared?.typeParameters ?? [];
    if (signature === undefined || declared === undefined || generic.length === 0) {
      continue;
    }
    const node = declaration === undefined ? undefined : project.declarationAt(declaration)?.node;
    if (
      declaration === undefined ||
      (inAnalysis(declaration.path) &&
        (node === undefined || (node.flags & NodeFlags.Ambient) === 0) &&
        !generic.some((id) => clients.has(id)))
    ) {
      continue;
    }
    const result = queries.returnTypeOf(declared);
    const given = queries.returnTypeOf(signature);
    if (result === undefined || given === undefined) {
      continue;
    }
    const passed = new Set(
      declared.parameters.flatMap((_parameter, at) => {
        const type = queries.parameterType(declared, at);
        return type === undefined
          ? []
          : reachOf()
              .writtenOver(type)
              .parameters.map((parameter) => parameter.id);
      }),
    );
    // A result the walk cannot finish may carry any type parameter, so it fills all it carries.
    const over = reachOf().writtenOver(result);
    const types = over.complete
      ? over.parameters
          .filter((parameter) => generic.includes(parameter.id) && !passed.has(parameter.id))
          .flatMap((parameter) => bound(project, result, given, parameter.id))
      : [awaited(project, given)];
    if (types.length > 0) {
      filled.push({ carried: awaited(project, given), types });
    }
  }
  if (filled.length === 0 && made.length === 0) {
    return [];
  }
  const chains = aliasChains(project, held);
  const memberIds = new Map<number, readonly string[]>();
  const members = (type: Type): readonly string[] => {
    const known = memberIds.get(type.id);
    if (known !== undefined) {
      return known;
    }
    const reached = reachOf().reachedFrom(type);
    const ofClasses = classMembers(project, held, reached.classes, "instance");
    const found = [
      ...[...reached.classes].flatMap((id) =>
        (ofClasses.get(id) ?? []).flatMap((member) =>
          (member.flags & SymbolFlags.Property) !== 0 ? [member.id] : [],
        ),
      ),
      ...reached.members.flatMap((member) =>
        (member.flags & SymbolFlags.Property) !== 0 ? chains.declarationsOf(member) : [],
      ),
    ];
    memberIds.set(type.id, found);
    return found;
  };
  return [
    ...new Set([
      ...filled.flatMap(({ carried, types }) => {
        const carries = new Set(members(carried));
        return types.flatMap((type) => members(type).filter((id) => carries.has(id)));
      }),
      ...made.flatMap(members),
    ]),
  ];
}

/** Where a value is read as a type: the assertions around it, and the positions it is written in. */
interface ReadAs {
  /** The type nodes of the `as` and angle-bracket assertions around the value. */
  readonly asserted: readonly Node[];
  /** The outermost expressions whose contextual types the value is read as. */
  readonly tops: readonly Expression[];
}

/**
 * Where one value is read as a type: each `as` and angle-bracket assertion around it,
 * through parentheses, `await` and `!`, and the outermost expression unless a statement
 * of its own or the object or callee of a further access holds it. A `satisfies` check
 * is stepped through and types nothing, its expression's type being its operand's. A
 * callback's result is read as well where the call taking the callback is, which may
 * hand it on inside its result, as `map` does.
 */
function readAs(value: Expression): ReadAs {
  const asserted: Node[] = [];
  let at: Expression = value;
  for (;;) {
    const parent = at.parent;
    if (isAsExpression(parent) || isTypeAssertion(parent)) {
      asserted.push(parent.type);
    } else if (
      !isParenthesizedExpression(parent) &&
      !isAwaitExpression(parent) &&
      !isNonNullExpression(parent) &&
      !isSatisfiesExpression(parent)
    ) {
      break;
    }
    at = parent;
  }
  const parent = at.parent;
  const unused =
    isExpressionStatement(parent) ||
    ((isPropertyAccessExpression(parent) ||
      isElementAccessExpression(parent) ||
      isCallExpression(parent)) &&
      parent.expression === at);
  // The call taking a callback encloses it, so each step reads further out and ends.
  const call = callTaking(at);
  const outer = call === undefined ? undefined : readAs(call);
  return {
    asserted: [...asserted, ...(outer?.asserted ?? [])],
    tops: [...(unused ? [] : [at]), ...(outer?.tops ?? [])],
  };
}

/** The call one value is returned to as a callback's result, an argument of that call. */
function callTaking(value: Expression): CallExpression | undefined {
  const parent = value.parent;
  let callback: Node | undefined;
  if (isArrowFunction(parent) && parent.body === value) {
    callback = parent;
  } else if (isReturnStatement(parent)) {
    let at: Node = parent.parent;
    while (!isFunctionLikeDeclaration(at) && !isSourceFile(at)) {
      at = at.parent;
    }
    callback = isArrowFunction(at) || isFunctionExpression(at) ? at : undefined;
  }
  let at = callback?.parent;
  while (at !== undefined && isParenthesizedExpression(at)) {
    at = at.parent;
  }
  return at !== undefined && isCallExpression(at) && at.expression !== callback ? at : undefined;
}

/** The `JSON` a call to `JSON.parse` names. */
function parsing(value: Expression): Node | undefined {
  const callee = isCallExpression(value) ? value.expression : undefined;
  return callee !== undefined &&
    isPropertyAccessExpression(callee) &&
    isIdentifier(callee.expression) &&
    callee.expression.text === "JSON" &&
    callee.name.text === "parse"
    ? callee.expression
    : undefined;
}

/**
 * The types each value of `values` typed `any` or `unknown` is read as ({@link readAs}),
 * but for a `JSON.parse` call of the standard library, which makes its value in sight.
 */
function madeTypes<Brand>(
  project: ProjectView<Brand>,
  values: readonly Expression[],
): readonly Type[] {
  if (values.length === 0) {
    return [];
  }
  const own = project.ownPaths();
  const parses = values.map(parsing);
  const globals = parses.flatMap((global) => (global === undefined ? [] : [global]));
  const standard = new Set(
    project
      .symbolsAt(globals.map((global) => project.handle(global)))
      .flatMap((symbol, at) =>
        symbol?.declarations.every((handle) => !own.has(handle.path)) === true ? [globals[at]] : [],
      ),
  );
  // An `await` around the value reads the value it resolves to.
  const valueTypes = typesAt(
    project,
    values.map((value) => (isAwaitExpression(value.parent) ? value.parent : value)),
  );
  const sites = values.flatMap((value, at) => {
    const parse = parses[at];
    const parsed = parse !== undefined && standard.has(parse);
    const type = valueTypes[at];
    const untyped = type !== undefined && (type.flags & ERASED) !== 0;
    return untyped && !parsed ? [readAs(value)] : [];
  });
  return [
    ...typesAt(
      project,
      sites.flatMap((site) => site.asserted),
    ),
    ...project.queries.contextualTypes(sites.flatMap((site) => site.tops)),
  ].flatMap((type) => type ?? []);
}

/** The value a promise of the standard library resolves to, through nested promises. */
function awaited<Brand>(project: ProjectView<Brand>, type: Type): Type {
  const { queries } = project;
  let at = type;
  for (const seen = new Set<number>(); !seen.has(at.id);) {
    seen.add(at.id);
    const symbol = queries.symbolOfType(at);
    const [resolved] = queries.typeArguments(at);
    const standard =
      symbol !== undefined &&
      PROMISES.has(symbol.name) &&
      symbol.declarations.every(
        (handle) => project.program.getSourceFileMetadata(handle.path)?.isDefaultLibrary === true,
      );
    if (!standard || resolved === undefined) {
      break;
    }
    at = resolved;
  }
  return at;
}

/**
 * The types an instantiated type puts where a declared type names `parameter`: matched
 * through type arguments, the constituents of an intersection, the parameters and result
 * of a call signature and the properties of an object type, and in a union every
 * constituent the declared union does not itself name.
 */
function bound<Brand>(
  project: ProjectView<Brand>,
  declared: Type,
  instantiated: Type,
  parameter: number,
  seen = new Set<string>(),
): Type[] {
  if (declared.id === parameter) {
    return [instantiated];
  }
  const pair = `${String(declared.id)}:${String(instantiated.id)}`;
  if (seen.has(pair)) {
    return [];
  }
  seen.add(pair);
  const { queries } = project;
  const deeper = (one: Type | undefined, given: Type | undefined): Type[] =>
    one === undefined || given === undefined ? [] : bound(project, one, given, parameter, seen);
  // A place of a rest the parameter types is declared as an indexed access over it, and
  // what the call passes there is one element of the type it binds.
  if (queries.indexedAccessOf(declared)?.object.id === parameter) {
    return [instantiated];
  }
  if (declared.isUnionType()) {
    const parts = queries.constituents(declared);
    if (parts.some((part) => part.id === parameter)) {
      const kept = new Set(parts.map((part) => part.id));
      const given = instantiated.isUnionType()
        ? queries.constituents(instantiated)
        : [instantiated];
      return given.filter((part) => !kept.has(part.id));
    }
  }
  if (declared.isIntersectionType()) {
    return queries.constituents(declared).flatMap((part) => deeper(part, instantiated));
  }
  const declaredArguments = queries.typeArguments(declared);
  const givenArguments = queries.typeArguments(instantiated);
  const found =
    declaredArguments.length !== givenArguments.length
      ? []
      : declaredArguments.flatMap((one, at) => deeper(one, givenArguments[at]));
  if (!declared.isObjectType() || !instantiated.isObjectType() || declaredArguments.length > 0) {
    return found;
  }
  const [signature] = queries.signaturesOf(declared, SignatureKind.Call);
  const [instance] = queries.signaturesOf(instantiated, SignatureKind.Call);
  if (signature !== undefined && instance !== undefined) {
    found.push(
      ...deeper(queries.returnTypeOf(signature), queries.returnTypeOf(instance)),
      ...signature.parameters.flatMap((_one, at) =>
        at < instance.parameters.length
          ? deeper(queries.typeAtPosition(signature, at), queries.typeAtPosition(instance, at))
          : [],
      ),
    );
  }
  const properties = queries.propertiesOf(declared);
  const types = queries.typesOfSymbols(properties);
  // The checker finds no private member by name, and a string key of its text is another member.
  properties.forEach((property, at) => {
    const key = keyName(property);
    if (key !== undefined) {
      found.push(...deeper(types[at], queries.propertyTypeOf(instantiated, key)));
    }
  });
  return found;
}
