/**
 * The places the values of a program go to. No value is followed: every place is read
 * once, with the type the value has and the type the place expects, for the names it is
 * given and for what is done with them there.
 */

import {
  canHaveDecorators,
  isArrayLiteralExpression,
  isArrowFunction,
  isAsExpression,
  isBinaryExpression,
  isBlock,
  isBindingElement,
  isCallExpression,
  isClassDeclaration,
  isClassExpression,
  isComputedPropertyName,
  isConditionalExpression,
  isDecorator,
  isElementAccessExpression,
  isExportAssignment,
  isExpression,
  isForOfStatement,
  isFunctionDeclaration,
  isFunctionExpression,
  isFunctionLikeDeclaration,
  isIdentifier,
  isIfStatement,
  isImportDeclaration,
  isInterfaceDeclaration,
  isJsxAttribute,
  isJsxExpression,
  isNamedImports,
  isNewExpression,
  isNonNullExpression,
  isObjectLiteralExpression,
  isParameterDeclaration,
  isParenthesizedExpression,
  isPrefixUnaryExpression,
  isPropertyAccessExpression,
  isPropertyAssignment,
  isReturnStatement,
  isSatisfiesExpression,
  isShorthandPropertyAssignment,
  isSpreadAssignment,
  isSpreadElement,
  isSourceFile,
  isTaggedTemplateExpression,
  isTemplateExpression,
  isTemplateSpan,
  isThrowStatement,
  isTypeAssertion,
  isTypeOfExpression,
  isTypePredicateNode,
  isVariableDeclaration,
  isVariableStatement,
  isVoidExpression,
  isYieldExpression,
  SyntaxKind,
  type CallExpression,
  type Expression,
  type FunctionLikeDeclaration,
  type ArrowFunction,
  type FunctionExpression,
  type NewExpression,
  type Node,
  isArrayBindingPattern,
  isAwaitExpression,
  isMethodDeclaration,
  isNumericLiteral,
  isStringLiteralLikeNode,
  NodeFlags,
  type ElementAccessExpression,
} from "@typescript/native/ast";
import {
  SignatureKind,
  SymbolFlags,
  TypeFlags,
  type Signature,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import { aliasChains, type AliasChains } from "../alias-chain.ts";
import { memberComponent, typesAt } from "../class-members.ts";
import { handedOn } from "../index/values.ts";
import { nodeKey, type Inventory } from "../inventory.ts";
import { relativePath } from "../paths.ts";
import { isComponentFile } from "../position.ts";
import type { Reference } from "../references.ts";
import type { ProjectView } from "../session.ts";
import { parenthesesRemoved } from "../unwrap.ts";
import { calleesOf, type Argument, type Callees } from "./callees.ts";
import type { DetectorInput } from "./lifecycle.ts";
import type { ProjectSites } from "./sites.ts";
import {
  LOCAL,
  isConversion,
  type Name,
  type Naming,
  NONE,
  PARAMETER,
  naming,
  SERIALIZED,
} from "./type-names.ts";

/** The methods that make texts of the elements only where no function orders them. */
const SORTS: ReadonlySet<string> = new Set(["sort", "toSorted"]);

/** The functions outside the analysis that convert their argument to a text or a number alone. */
const TEXT_FUNCTIONS: ReadonlySet<string> = new Set(["String", "Number", "BigInt"]);

/** The methods outside the analysis that convert their receiver, or its elements, to a text. */
const TEXT_METHODS: ReadonlySet<string> = new Set(["join", "sort", "toSorted", "toString", LOCAL]);

/** The operators that convert an object operand. */
const CONVERTING: ReadonlySet<SyntaxKind> = new Set([
  SyntaxKind.PlusToken,
  SyntaxKind.PlusEqualsToken,
  SyntaxKind.MinusToken,
  SyntaxKind.MinusEqualsToken,
  SyntaxKind.AsteriskToken,
  SyntaxKind.AsteriskEqualsToken,
  SyntaxKind.AsteriskAsteriskToken,
  SyntaxKind.SlashToken,
  SyntaxKind.SlashEqualsToken,
  SyntaxKind.PercentToken,
  SyntaxKind.LessThanToken,
  SyntaxKind.GreaterThanToken,
  SyntaxKind.LessThanEqualsToken,
  SyntaxKind.GreaterThanEqualsToken,
]);

/** The comparisons that convert an object only where the other operand is a primitive. */
const LOOSE: ReadonlySet<SyntaxKind> = new Set([
  SyntaxKind.EqualsEqualsToken,
  SyntaxKind.ExclamationEqualsToken,
]);

/** The comparisons that read only which object a value is. */
const IDENTITY: ReadonlySet<SyntaxKind> = new Set([
  SyntaxKind.EqualsEqualsEqualsToken,
  SyntaxKind.ExclamationEqualsEqualsToken,
]);

/** Whether an expression is written `null` or `undefined`, which `==` compares and never converts. */
function isNothing(node: Node): boolean {
  return node.kind === SyntaxKind.NullKeyword || (isIdentifier(node) && node.text === "undefined");
}

/**
 * `text` calls the textual methods but `toLocaleString`, `local` that one too, `serialized`
 * `toJSON`, `call` the one it names, `outside` may do all, `erased` hides who does, and
 * `named` picks a member by a name put together.
 */
export type How =
  "text" | "local" | "serialized" | "outside" | "erased" | "named" | `call ${string}`;

/** What a place does with the values it is given. */
export interface Taken {
  readonly how: How;
  readonly names: ReadonlySet<Name>;
  readonly detail: string;
  readonly at: Node;
  /** The declaration the place is written in. */
  readonly within: string;
}

/** A value at a place, and the declaration the place is written in. */
interface Placed<Value extends Node = Expression> {
  readonly value: Value;
  readonly within: string;
  /** What the value is compared with, or the place it goes to where no context types it. */
  readonly other?: Node | undefined;
}

/** Every place of one project's own files that a value goes to, by what is asked of it. */
interface Places {
  readonly converted: readonly Placed[];
  /** The operands of `==` and `!=`, each beside the other. */
  readonly compared: readonly Placed[];
  /** The places typed by their context, but for a call's arguments. */
  readonly typed: readonly Placed[];
  /**
   * What goes where another node says the type: what `Object.assign` copies from, beside what
   * it copies into, a default no type is written for, beside the name it is given, and what a
   * type guard tells the type of, beside that type.
   */
  readonly copied: readonly Placed<Node>[];
  /** What a `for…of` over a target declared elsewhere iterates, each beside that target. */
  readonly iterated: readonly Placed[];
  /** The parts of an expression the checker makes one type of, each beside the whole. */
  readonly united: readonly Placed[];
  /** The answers of a function that writes no result type, each beside what names the function. */
  readonly answered: readonly Placed[];
  /** What code out of sight reads: a class with a decorator, a component file's names, a root's value. */
  readonly shown: readonly Placed<Node>[];
  /** The objects a name put together picks a member of, each beside the access. */
  readonly picked: readonly Placed[];
  /** The values the language calls a method of by itself. */
  readonly called: readonly (Placed<Node> & { readonly methods: readonly string[] })[];
  /** The methods that answer an iterator, whose own methods the language calls. */
  readonly iterating: readonly Placed<Node>[];
  /** The places that take any value and say nothing of it. */
  readonly untyped: readonly Placed[];
  readonly calls: readonly { readonly node: CallExpression; readonly within: string }[];
  readonly made: readonly { readonly node: NewExpression; readonly within: string }[];
  /** The name of each class and interface, whose bases its values are instances of too. */
  readonly types: ReadonlyMap<string, Node>;
}

const UNARY: ReadonlySet<SyntaxKind> = new Set([
  SyntaxKind.PlusToken,
  SyntaxKind.MinusToken,
  SyntaxKind.TildeToken,
]);

/** The operands one node converts to a text or a number. */
function convertedBy(node: Node): readonly Expression[] {
  if (isTemplateExpression(node)) {
    return isTaggedTemplateExpression(node.parent)
      ? []
      : node.templateSpans.map((span) => span.expression);
  }
  if (isBinaryExpression(node)) {
    return CONVERTING.has(node.operatorToken.kind)
      ? [node.left, node.right]
      : node.operatorToken.kind === SyntaxKind.InKeyword
        ? [node.left]
        : [];
  }
  if (isPrefixUnaryExpression(node)) {
    return UNARY.has(node.operator) ? [node.operand] : [];
  }
  if (isElementAccessExpression(node)) {
    return [node.argumentExpression];
  }
  if (isComputedPropertyName(node)) {
    return [node.expression];
  }
  return isJsxExpression(node) && node.expression !== undefined && !isJsxAttribute(node.parent)
    ? [node.expression]
    : [];
}

/**
 * Whether a node answers for a function that writes no result type and is called where it
 * is written: the call's own place is then the only one the value goes to.
 */
function answersInPlace(node: Node): boolean {
  if (!isReturnStatement(node) && !isArrowFunction(node)) {
    return false;
  }
  let fn: Node = node;
  while (!isFunctionLikeDeclaration(fn) && !isSourceFile(fn)) {
    fn = fn.parent;
  }
  if ((!isArrowFunction(fn) && !isFunctionExpression(fn)) || fn.type !== undefined) {
    return false;
  }
  let at: Node = fn;
  while (isParenthesizedExpression(at.parent)) {
    at = at.parent;
  }
  return isCallExpression(at.parent) && at.parent.expression === at;
}

/** The expressions one node hands to a place its context types, but for a call's arguments. */
function placedBy(node: Node): readonly Expression[] {
  if (isTypeAssertion(node)) {
    return [node.expression];
  }
  if (isYieldExpression(node)) {
    return node.expression === undefined ? [] : [node.expression];
  }
  if (isBindingElement(node)) {
    return node.initializer === undefined ? [] : [node.initializer];
  }
  if (isJsxExpression(node)) {
    return node.expression === undefined ? [] : [node.expression];
  }
  // A `satisfies` check leaves its operand the type it has.
  return isCallExpression(node) ||
    isNewExpression(node) ||
    isSatisfiesExpression(node) ||
    answersInPlace(node)
    ? []
    : handedOn(node);
}

/**
 * The parts one expression is made of by its type: the elements of a list, a spread one by
 * the list it spreads, and the branches of a choice.
 */
function unitedBy(node: Node): readonly Expression[] {
  if (isArrayLiteralExpression(node)) {
    return node.elements.map((one) => (isSpreadElement(one) ? one.expression : one));
  }
  return isConditionalExpression(node)
    ? [node.whenTrue, node.whenFalse]
    : isBinaryExpression(node) && CHOOSING.has(node.operatorToken.kind)
      ? // The left operand of `&&` is the value only where it is falsy, which no object is.
        node.operatorToken.kind === SyntaxKind.AmpersandAmpersandToken
        ? [node.right]
        : [node.left, node.right]
      : [];
}

/** The name a declaration is written with, where it has one. */
const nameIn = (node: Node): Node | undefined => (node as { readonly name?: Node }).name;

/** The default of a parameter or of a name in a pattern that writes no type, and that name. */
function defaultOf(node: Node): readonly [Expression | undefined, Node?] {
  return isParameterDeclaration(node) && node.type === undefined
    ? [node.initializer, node.name]
    : isShorthandPropertyAssignment(node)
      ? [node.objectAssignmentInitializer, node.name]
      : [undefined];
}

/** Whether an element access picks a member by a name put together. */
function picks(node: ElementAccessExpression): boolean {
  const key = node.argumentExpression;
  return !isStringLiteralLikeNode(key) && !isNumericLiteral(key);
}

/** What a type guard tells the type of: the parameter it names, beside the type. */
function guardedBy(node: Node): { readonly value: Node; readonly other: Node } | undefined {
  if (!isTypePredicateNode(node) || node.type === undefined) {
    return undefined;
  }
  const name = node.parameterName.getText();
  for (let at = node.parent; !isSourceFile(at); at = at.parent) {
    const { parameters } = at as { readonly parameters?: readonly { readonly name: Node }[] };
    if (parameters !== undefined) {
      const of = parameters.find((one) => one.name.getText() === name);
      return of === undefined ? undefined : { value: of.name, other: node.type };
    }
  }
  return undefined;
}

/** The function of the language that picks a member by the name it is given. */
const REFLECTED = "Reflect.get";

/** The method a loop asks for an iterator, as it is written. */
const ITERATOR = "[Symbol.iterator]";

/** The names of the methods that answer an iterator, as they are written. */
const ITERATORS: ReadonlySet<string> = new Set(["[Symbol.asyncIterator]", ITERATOR]);

/** The function a node stands in, or none at the top of its file. */
function functionAround(node: Node): FunctionLikeDeclaration | undefined {
  let at = node.parent;
  while (!isFunctionLikeDeclaration(at) && !isSourceFile(at)) {
    at = at.parent;
  }
  return isFunctionLikeDeclaration(at) ? at : undefined;
}

/** Whether a function is written `async`. */
function isAsync(fn: FunctionLikeDeclaration | undefined): boolean {
  return fn?.modifiers?.some((one) => one.kind === SyntaxKind.AsyncKeyword) === true;
}

/** The values a node makes the language call a method of, each with the names it calls. */
function languageCalls(
  node: Node,
): readonly { readonly value: Node; readonly methods: readonly string[] }[] {
  const calls = (value: Node | undefined, ...methods: readonly string[]) =>
    value === undefined ? [] : [{ value, methods }];
  if (isYieldExpression(node)) {
    return node.asteriskToken === undefined
      ? []
      : calls(node.expression, ...(isAsync(functionAround(node)) ? ITERATORS : [ITERATOR]));
  }
  if (isForOfStatement(node)) {
    return calls(node.expression, ...(node.awaitModifier === undefined ? [ITERATOR] : ITERATORS));
  }
  if (isSpreadElement(node)) {
    return calls(node.expression, ITERATOR);
  }
  if (isAwaitExpression(node)) {
    return calls(node.expression, "then");
  }
  if (isArrayBindingPattern(node)) {
    return calls(node, ITERATOR);
  }
  if (isVariableDeclaration(node) && (node.parent.flags & NodeFlags.Using) !== 0) {
    // `await using` carries the flags of both `using` and `const`.
    const waits = (node.parent.flags & NodeFlags.Const) !== 0;
    // The name a loop declares has the type of the element it is given.
    return calls(
      node.initializer ?? node.name,
      "[Symbol.dispose]",
      ...(waits ? ["[Symbol.asyncDispose]"] : []),
    );
  }
  if (isBinaryExpression(node)) {
    return node.operatorToken.kind === SyntaxKind.InstanceOfKeyword
      ? calls(node.right, "[Symbol.hasInstance]")
      : node.operatorToken.kind === SyntaxKind.EqualsToken && isArrayLiteralExpression(node.left)
        ? calls(node.right, ITERATOR)
        : [];
  }
  const fn = isReturnStatement(node)
    ? functionAround(node)
    : isArrowFunction(node)
      ? node
      : undefined;
  const answer = isReturnStatement(node)
    ? node.expression
    : isArrowFunction(node) && isExpression(node.body)
      ? node.body
      : undefined;
  return isAsync(fn) ? calls(answer, "then") : [];
}

/** What a function answers and yields by a statement of its own. */
function returnedBy(fn: FunctionLikeDeclaration): readonly Expression[] {
  const found: Expression[] = [];
  const visit = (node: Node): void => {
    if ((isReturnStatement(node) || isYieldExpression(node)) && node.expression !== undefined) {
      found.push(node.expression);
    }
    if (!isFunctionLikeDeclaration(node)) {
      node.forEachChild(visit);
    }
  };
  fn.body?.forEachChild(visit);
  return found;
}

/** What a function that writes no result type answers and yields, where it does so more than once. */
function answersOf(fn: Node): readonly Expression[] {
  const found = isFunctionLikeDeclaration(fn) && fn.type === undefined ? returnedBy(fn) : [];
  return found.length > 1 ? found : [];
}

/** Whether a class or a member of it carries a decorator, by which a framework reads it. */
function isShown(node: Node): boolean {
  return (
    (isClassDeclaration(node) || isClassExpression(node)) &&
    [node, ...node.members].some(
      (one) => canHaveDecorators(one) && one.modifiers?.some(isDecorator) === true,
    )
  );
}

/** What names each value that is read of a class or a statement handed out of the analysis. */
function shownBy(node: Node): readonly Node[] {
  if (isClassDeclaration(node) || isClassExpression(node)) {
    return node.members.flatMap((one) => nameIn(one) ?? []);
  }
  if (isVariableStatement(node)) {
    return node.declarationList.declarations.map((one) => one.name);
  }
  if (isImportDeclaration(node)) {
    const { name, namedBindings } = node.importClause ?? {};
    return [
      ...(name === undefined ? [] : [name]),
      ...(namedBindings !== undefined && isNamedImports(namedBindings)
        ? namedBindings.elements.map((one) => one.name)
        : []),
    ];
  }
  if (isFunctionDeclaration(node) || isVariableDeclaration(node)) {
    return node.name === undefined ? [] : [node.name];
  }
  return isExportAssignment(node) ? [node.expression] : [];
}

/** Whether a callee is written `Object.assign`. */
function isObjectAssign(callee: Expression): boolean {
  return (
    isPropertyAccessExpression(callee) &&
    isIdentifier(callee.expression) &&
    callee.expression.text === "Object" &&
    callee.name.text === "assign"
  );
}

/** The outermost literal a value is handed on in, below any assertion, whose place takes the value too. */
function literalAround(value: Node): Expression | undefined {
  let found: Expression | undefined;
  let at = value;
  while (handsOn(at) && !isAsExpression(at.parent) && !isTypeAssertion(at.parent)) {
    at = at.parent;
    if (isArrayLiteralExpression(at) || isObjectLiteralExpression(at)) {
      found = at;
    }
  }
  return found;
}

function placesOf<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  targetRoot: string,
  roots: ReadonlySet<string>,
): Places {
  const found = {
    converted: [] as Placed[],
    compared: [] as Placed[],
    typed: [] as Placed[],
    copied: [] as Placed<Node>[],
    iterated: [] as Placed[],
    united: [] as Placed[],
    answered: [] as Placed[],
    shown: [] as Placed<Node>[],
    picked: [] as Placed[],
    called: [] as (Placed<Node> & { readonly methods: readonly string[] })[],
    iterating: [] as Placed<Node>[],
    untyped: [] as Placed[],
    calls: [] as { readonly node: CallExpression; readonly within: string }[],
    made: [] as { readonly node: NewExpression; readonly within: string }[],
    types: new Map<string, Node>(),
  };
  for (const file of project.ownSourceFiles()) {
    const component = isComponentFile(file);
    const visit = (node: Node, around: string): void => {
      const id = held.declarations.get(nodeKey(file, node));
      const within = id ?? around;
      const at = (values: readonly Expression[], other?: Node): readonly Placed[] =>
        values.map((value) => ({ value, within, other }));
      found.converted.push(...at(convertedBy(node)));
      found.typed.push(...at(placedBy(node)));
      found.united.push(...at(unitedBy(node), node));
      const [value, name] = defaultOf(node);
      if (value !== undefined) {
        found.copied.push(...at([value], name));
      }
      const guarded = guardedBy(node);
      if (guarded !== undefined) {
        found.copied.push({ ...guarded, within });
      }
      if (isElementAccessExpression(node) && picks(node)) {
        found.picked.push({ value: node.expression, within, other: node });
      }
      found.called.push(...languageCalls(node).map((one) => ({ ...one, within })));
      if (isMethodDeclaration(node) && ITERATORS.has(node.name.getText())) {
        found.iterating.push({ value: node.name, within });
      }
      const answers = answersOf(node);
      if (answers.length > 0) {
        found.answered.push(...at(answers, nameIn(node) ?? node));
      }
      if (
        isShown(node) ||
        (component && node.parent === file) ||
        (id !== undefined && roots.has(id))
      ) {
        found.shown.push(...shownBy(node).map((value) => ({ value, within })));
      }
      if (
        isBinaryExpression(node) &&
        LOOSE.has(node.operatorToken.kind) &&
        !isNothing(node.left) &&
        !isNothing(node.right)
      ) {
        found.compared.push(...at([node.left], node.right), ...at([node.right], node.left));
      } else if (isForOfStatement(node) && isExpression(node.initializer)) {
        found.iterated.push(...at([node.expression], node.initializer));
      } else if (isThrowStatement(node)) {
        found.untyped.push(...at([node.expression]));
      } else if (isTaggedTemplateExpression(node) && isTemplateExpression(node.template)) {
        found.untyped.push(...at(node.template.templateSpans.map((span) => span.expression)));
      } else if (isCallExpression(node)) {
        found.calls.push({ node, within });
        const [into, ...from] = node.arguments;
        if (into !== undefined && isObjectAssign(node.expression)) {
          found.copied.push(...at(from, into));
        }
      } else if (isNewExpression(node)) {
        found.made.push({ node, within });
      } else if (
        id !== undefined &&
        (isClassDeclaration(node) || isClassExpression(node) || isInterfaceDeclaration(node)) &&
        (node.name !== undefined || isClassDeclaration(node))
      ) {
        found.types.set(id, node.name ?? node);
      }
      node.forEachChild((child) => {
        visit(child, within);
      });
    };
    file.forEachChild((child) => {
      visit(child, `${relativePath(targetRoot, file.fileName) ?? file.fileName}:1:1`);
    });
  }
  return found;
}

/** Whether one use of a name only tests its value, or is no use of it. */
function tests(use: Node): boolean {
  const { parent } = use;
  if (isBinaryExpression(parent)) {
    const { kind } = parent.operatorToken;
    return (
      IDENTITY.has(kind) ||
      (LOOSE.has(kind) && (isNothing(parent.left) || isNothing(parent.right))) ||
      (kind === SyntaxKind.InstanceOfKeyword && parent.left === use)
    );
  }
  return (
    (isPropertyAccessExpression(parent) && parent.name === use) ||
    isTypeOfExpression(parent) ||
    isVoidExpression(parent) ||
    isTypePredicateNode(parent) ||
    (isPrefixUnaryExpression(parent) && parent.operator === SyntaxKind.ExclamationToken) ||
    (isIfStatement(parent) && parent.expression === use) ||
    (isConditionalExpression(parent) && parent.condition === use)
  );
}

/** The operators that answer one of their operands. */
const CHOOSING: ReadonlySet<SyntaxKind> = new Set([
  SyntaxKind.QuestionQuestionToken,
  SyntaxKind.BarBarToken,
  SyntaxKind.AmpersandAmpersandToken,
]);

/** Whether an expression's value is its parent's, or lies in it. */
function handsOn(node: Node): boolean {
  const { parent } = node;
  return (
    isParenthesizedExpression(parent) ||
    isAsExpression(parent) ||
    isSatisfiesExpression(parent) ||
    isTypeAssertion(parent) ||
    isNonNullExpression(parent) ||
    isArrayLiteralExpression(parent) ||
    isObjectLiteralExpression(parent) ||
    isSpreadAssignment(parent) ||
    (isSpreadElement(parent) && isArrayLiteralExpression(parent.parent)) ||
    (isPropertyAssignment(parent) && parent.initializer === node) ||
    isShorthandPropertyAssignment(parent) ||
    (isConditionalExpression(parent) && parent.condition !== node) ||
    (isBinaryExpression(parent) && CHOOSING.has(parent.operatorToken.kind))
  );
}

/** The parameter one place of a signature is, in the function that runs: behind an overload, its body. */
function parameterAt<Brand>(
  project: ProjectView<Brand>,
  signature: Signature | undefined,
  place: number,
):
  | { readonly fn: FunctionLikeDeclaration; readonly name: Node; readonly behind: boolean }
  | undefined {
  const declaration = signature?.declaration;
  const written = declaration === undefined ? undefined : project.declarationAt(declaration)?.node;
  if (written === undefined || !isFunctionLikeDeclaration(written)) {
    return undefined;
  }
  let fn = written;
  if (written.body === undefined) {
    written.parent.forEachChild((one) => {
      if (
        isFunctionLikeDeclaration(one) &&
        one.kind === written.kind &&
        one.body !== undefined &&
        nameIn(one)?.getText() === nameIn(written)?.getText()
      ) {
        fn = one;
      }
    });
  }
  const parameters = fn.parameters.filter(
    ({ name }) => !(isIdentifier(name) && name.text === "this"),
  );
  const last = parameters.at(-1);
  const parameter = parameters[place] ?? (last?.dotDotDotToken === undefined ? undefined : last);
  return fn.body === undefined || parameter === undefined
    ? undefined
    : { fn, name: parameter.name, behind: fn !== written };
}

/**
 * What a function of the target does with one of its parameters whose type says nothing of
 * it: nothing where it only tests it, by `typeof`, `instanceof`, a comparison, `void` or a
 * condition; what a conversion, a serializer or code outside the analysis does that it
 * hands the parameter to; and otherwise nobody can tell.
 */
function fates<Brand>(
  project: ProjectView<Brand>,
  callees: Callees,
): (signature: Signature | undefined, place: number) => ReadonlySet<How> {
  const known = new Map<Node, Set<How>>();
  const reading: Node[] = [];
  const erased: ReadonlySet<How> = new Set(["erased"]);
  const picked: ReadonlySet<How> = new Set(["erased", "named"]);
  const fate = (signature: Signature | undefined, place: number): ReadonlySet<How> => {
    const parameter = parameterAt(project, signature, place);
    if (parameter === undefined || !isIdentifier(parameter.name)) {
      return erased;
    }
    const { fn, name } = parameter;
    const answered = known.get(name);
    if (answered !== undefined) {
      // The answer of a function still being read is not whole for another one.
      return reading.includes(name) && reading.at(-1) !== name ? erased : answered;
    }
    const found = new Set<How>();
    known.set(name, found);
    reading.push(name);
    const visit = (node: Node): void => {
      if (isIdentifier(node) && node.text === name.text && node !== name) {
        usedAs(node).forEach((how) => found.add(how));
      }
      node.forEachChild(visit);
    };
    fn.body?.forEachChild(visit);
    reading.pop();
    return found;
  };
  const NOTHING: ReadonlySet<How> = new Set();
  const usedAs = (use: Node): ReadonlySet<How> => {
    let at = use;
    while (isParenthesizedExpression(at.parent)) {
      at = at.parent;
    }
    // A value handed on in another, as an element or one of two, is handed on.
    let whole = at;
    while (handsOn(whole)) {
      whole = whole.parent;
    }
    if (tests(at)) {
      return NOTHING;
    }
    const { parent } = whole;
    if (
      (isTemplateSpan(parent) && !isTaggedTemplateExpression(parent.parent.parent)) ||
      (isBinaryExpression(parent) &&
        (LOOSE.has(parent.operatorToken.kind) || CONVERTING.has(parent.operatorToken.kind)))
    ) {
      return new Set(["text"]);
    }
    if (isElementAccessExpression(parent) && parent.expression === whole && picks(parent)) {
      return picked;
    }
    if (!isCallExpression(parent) || parent.expression === whole) {
      return erased;
    }
    if (callees.serializer(parent) !== undefined) {
      return new Set(["serialized"]);
    }
    if (callees.name(parent) === REFLECTED && parent.arguments[0] === whole) {
      return picked;
    }
    if (callees.outside(parent)) {
      return new Set([TEXT_FUNCTIONS.has(callees.name(parent)) ? "text" : "outside"]);
    }
    const argument = isSpreadElement(whole) ? whole.expression : whole;
    const passed = (callees.arguments(parent) ?? []).filter(({ value }) => value === argument);
    return passed.length === 0
      ? erased
      : new Set(passed.flatMap((one) => [...fate(one.signature, one.place)]));
  };
  return fate;
}

/**
 * What else says the type of a value: the types it is checked against by `satisfies`, the
 * expression under an assertion, which changes the type and not the value, and each branch
 * of a choice, whose types the checker unites and may drop one of.
 */
function besides(value: Node): readonly Node[] {
  if (isSatisfiesExpression(value)) {
    return [value.type, ...besides(value.expression)];
  }
  if (isAsExpression(value) || isTypeAssertion(value) || isNonNullExpression(value)) {
    return [value.expression, ...besides(value.expression)];
  }
  if (isParenthesizedExpression(value)) {
    return besides(value.expression);
  }
  return isArrayLiteralExpression(value)
    ? []
    : unitedBy(value).flatMap((one) => [one, ...besides(one)]);
}

/** Whether `==` converts an object compared with a value of the type: a primitive, or nobody can say. */
function converts(type: Type): boolean {
  const nothing = TypeFlags.Null | TypeFlags.Undefined | TypeFlags.Void;
  return (type.flags & (TypeFlags.Primitive | TypeFlags.Any | TypeFlags.Unknown) & ~nothing) !== 0;
}

/** Whether an expression is written of texts, numbers, and lists and tables of them alone. */
function isData(node: Node): boolean {
  return (
    isStringLiteralLikeNode(node) ||
    isNumericLiteral(node) ||
    isTemplateExpression(node) ||
    node.kind === SyntaxKind.TrueKeyword ||
    node.kind === SyntaxKind.FalseKeyword ||
    node.kind === SyntaxKind.NullKeyword ||
    (isPrefixUnaryExpression(node) && isData(node.operand)) ||
    (isArrayLiteralExpression(node) && node.elements.every(isData)) ||
    (isObjectLiteralExpression(node) &&
      node.properties.every((one) => isPropertyAssignment(one) && isData(one.initializer)))
  );
}

/** Whether a function is written in place and says no type itself: what it answers is read where it does. */
function isUntyped(node: Node): node is ArrowFunction | FunctionExpression {
  return (
    (isArrowFunction(node) || isFunctionExpression(node)) &&
    node.type === undefined &&
    node.parameters.every((one) => one.type === undefined && one.initializer === undefined)
  );
}

/** Every place one project's values go to, each read for what it does once one of its names is met. */
function takenIn<Brand>(
  input: DetectorInput<Brand>,
  places: Places,
  callees: Callees,
  types: Naming,
  take: (one: Taken) => void,
): void {
  const { project } = input;
  const { queries } = project;
  const add = (
    how: How,
    named: ReadonlySet<Name>,
    detail: string,
    { value: at, within }: Placed<Node>,
  ): void => {
    if (named.size > 0) {
      take({ how, names: named, detail, at, within });
    }
  };
  type Each = (type: Type, placed: Placed<Node>, at: number, node: Node) => void;
  const isCalled = (type: Type | undefined): boolean =>
    type !== undefined &&
    queries
      .constituents(type)
      .some((one) => queries.signaturesOf(one, SignatureKind.Call).length > 0);
  const readNow = (placed: readonly Placed<Node>[], each: Each): void => {
    const nodes = placed.flatMap((one, at) =>
      [one.value, ...besides(one.value)]
        .filter((node) => !isData(node))
        .map((node) => ({ node, one, at })),
    );
    typesAt(
      project,
      nodes.map(({ node }) => node),
    ).forEach((type, index) => {
      const found = nodes[index];
      if (type !== undefined && found !== undefined) {
        each(type, found.one, found.at, found.node);
      }
    });
  };
  const read = (
    placed: readonly Placed<Node>[],
    each: Each,
    goes: (at: number) => {
      readonly as?: Type | undefined;
      readonly to?: readonly (Type | undefined)[];
      /** Whether all that a function given there takes and answers is typed by the place alone. */
      readonly called?: () => boolean;
    } = () => ({}),
  ): void => {
    readNow(placed, (type, one, at, node) => {
      const { as = type, to = [], called } = goes(at);
      if (
        isUntyped(node) &&
        to.some(isCalled) &&
        ((isBlock(node.body) && returnedBy(node).length === 0) || called?.() === true)
      ) {
        return;
      }
      types.later(as, to, () => {
        each(type, one, at, node);
      });
    });
  };
  const isPrimitive = (type: Type | undefined): boolean =>
    type !== undefined && (type.flags & TypeFlags.Primitive) !== 0;
  read(places.converted, (type, one) => {
    const open = !type.isObjectType() && !type.isUnionType() && !type.isIntersectionType();
    if (open && !isPrimitive(type) && isPrimitive(queries.baseConstraintOf(type))) {
      return;
    }
    add("text", types.top(type), "converted to a text", one);
    // A type not worked out yet may be anything of what it is made of.
    if (open && !type.isTypeParameter()) {
      add("erased", types.names(type), "", one);
    }
  });
  const beside = (placed: readonly Placed<Node>[]): (Type | undefined)[] =>
    typesAt(
      project,
      placed.flatMap(({ other }) => other ?? []),
    );
  const others = beside(places.compared);
  read(places.compared, (type, one, at) => {
    const other = others[at];
    if (other !== undefined && queries.constituents(other).some(converts)) {
      add("text", types.top(type), "compared with a primitive", one);
    }
  });
  read(places.untyped, (type, one) => {
    add("erased", types.names(type), "", one);
  });
  const into = beside(places.copied);
  read(
    places.copied,
    (type, one, at) => {
      const target = into[at];
      if (target !== undefined) {
        add("erased", types.relate(type, target, one.value), "", one);
      }
    },
    (at) => ({ to: [into[at]] }),
  );
  const targets = beside(places.iterated);
  read(
    places.iterated,
    (type, one, at) => {
      const target = targets[at];
      // An iterable hands on what its type arguments name, whichever of them it is.
      const elements = queries.constituents(type).flatMap((part) => queries.typeArguments(part));
      if (target === undefined || elements.length === 0) {
        add("erased", types.names(type), "", one);
        return;
      }
      for (const element of elements) {
        add("erased", types.relate(element, target, one.value), "", one);
      }
    },
    (at) => ({ to: [targets[at]] }),
  );
  const unions = beside(places.united);
  read(
    places.united,
    (type, one, at) => {
      const whole = unions[at];
      const listed = one.other !== undefined && isArrayLiteralExpression(one.other);
      const element = listed && whole !== undefined ? queries.typeArguments(whole)[0] : whole;
      const parts = isSpreadElement(one.value.parent) ? queries.typeArguments(type) : [type];
      if (element !== undefined) {
        for (const part of parts) {
          add("erased", types.relate(part, element, one.value), "", one);
        }
      }
    },
    (at) => ({ to: [unions[at]] }),
  );
  /** What the functions of a type answer, and what their promises and generators hold. */
  const answersIn = (type: Type | undefined): readonly Type[] =>
    (type === undefined ? [] : queries.signaturesOf(type, SignatureKind.Call)).flatMap(
      (signature) => {
        const result = queries.returnTypeOf(signature);
        return result === undefined
          ? []
          : [result, ...(result.isObjectType() ? queries.typeArguments(result) : [])];
      },
    );
  const functions = beside(places.answered);
  read(
    places.answered,
    (type, one, at) => {
      for (const result of answersIn(functions[at])) {
        add("erased", types.relate(type, result, one.value), "", one);
      }
    },
    (at) => ({ to: [functions[at]] }),
  );
  read(places.shown, (type, one) => {
    for (const part of [type, ...answersIn(type)]) {
      add("erased", types.names(part), "", one);
    }
  });
  const members = beside(places.picked);
  // A name may pick a member of an interface that no class in question comes near.
  readNow(places.picked, (type, one, at, node) => {
    const member = members[at];
    // An assertion on the object says what the key may be, and the object is what it was.
    if (node !== one.value || (member !== undefined && types.erases(member))) {
      add("named", types.top(type), "", one);
    }
  });
  read(places.called, (type, one, at) => {
    for (const method of places.called[at]?.methods ?? []) {
      add(`call ${method}`, types.top(type), "called by the language", one);
    }
  });
  read(places.iterating, (type, one) => {
    for (const iterator of answersIn(type)) {
      for (const method of ["next", "return", "throw"] as const) {
        add(`call ${method}`, types.top(iterator), "called by the language", one);
      }
    }
  });
  const contexts = queries.contextualTypes(places.typed.map((one) => one.value));
  // A literal handed over whole is read where it goes, so its parts need no place there.
  const literals = places.typed.map((one) => literalAround(one.value));
  const whole = queries.contextualTypes(literals.flatMap((literal) => literal ?? []));
  let next = 0;
  const around = literals.map((literal) => (literal === undefined ? undefined : whole[next++]));
  read(
    places.typed,
    (type, one, at) => {
      const context = contexts[at];
      const outer = around[at];
      if (context !== undefined && (outer === undefined || !types.erases(outer))) {
        add("erased", types.relate(type, context, one.value), "", one);
      }
    },
    (at) => ({ to: [contexts[at]], called: () => true }),
  );

  const loosely = new Map<Node, boolean>();
  /** Whether the checker finds no type for what a call answers. */
  const answersLoosely = (node: Expression): boolean => {
    let known = loosely.get(node);
    if (known === undefined) {
      const [answer] = typesAt(project, [node]);
      known = answer !== undefined && types.erases(answer);
      loosely.set(node, known);
    }
    return known;
  };
  const fate = fates(project, callees);
  const passed = [...places.calls, ...places.made].flatMap(({ node, within }) =>
    (callees.arguments(node) ?? (node.arguments ?? []).map((value) => ({ value }))).map(
      (argument) => ({
        node,
        within,
        value: argument.value,
        argument: "signature" in argument ? argument : undefined,
      }),
    ),
  );
  read(
    passed,
    (valued, one, at, from) => {
      const { node, argument } = passed[at] ?? {};
      if (node === undefined) {
        return;
      }
      // Of a list that is spread, the call says which part of it the place is given.
      if (argument?.given !== undefined && from !== one.value) {
        return;
      }
      const type = argument?.given ?? valued;
      const callee = callees.name(node);
      const serializer = callees.serializer(node);
      if (serializer !== undefined) {
        add("serialized", types.names(type), `passed to ${serializer}`, one);
        return;
      }
      if (callees.outside(node)) {
        if (TEXT_FUNCTIONS.has(callee)) {
          add("text", types.top(type), `passed to ${callee}`, one);
        } else {
          const { how, names } = leftOutside(types, project, type, argument, one.value);
          add(how, names, `passed to ${callee}`, one);
          // What the language hands back with no type is handed back out of sight.
          if (names.size < types.names(type).size && answersLoosely(node)) {
            add("erased", types.names(type), "", one);
          }
          if (callee === REFLECTED && argument?.place === 0) {
            add("named", types.top(type), "", one);
          }
        }
        return;
      }
      const declared = argument?.declared;
      const meant = parameterAt(project, argument?.signature, argument?.place ?? 0);
      const [taking] = meant?.behind === true ? typesAt(project, [meant.name]) : [];
      if (taking !== undefined && !types.erases(taking)) {
        add("erased", types.relate(type, taking, one.value), "", one);
      }
      const hidden = taking !== undefined && types.erases(taking);
      if (declared !== undefined && !types.erases(declared) && !hidden) {
        const place = argument?.instantiated ?? declared;
        add("erased", types.relate(type, place, one.value), "", one);
        if (place.id !== declared.id) {
          types.enter(type, declared, one.value);
        }
        return;
      }
      for (const how of fate(argument?.signature, argument?.place ?? 0)) {
        add(how, how === "text" ? types.top(type) : types.names(type), `passed to ${callee}`, one);
      }
    },
    (at) => {
      const { node, argument } = passed[at] ?? {};
      return {
        as: argument?.given,
        to: [argument?.declared, argument?.instantiated],
        // A generic of the program and a library's may keep what the function answers.
        called: () =>
          node !== undefined &&
          (callees.outside(node)
            ? !callees.library(node)
            : argument?.declared?.id === argument?.instantiated?.id),
      };
    },
  );
  // What each generic the program makes or calls stands for inside the generic.
  const generics = [...places.calls, ...places.made].filter(({ node }) => !callees.outside(node));
  readNow(
    generics.map(({ node: value, within }) => ({ value, within })),
    (type, { value }, at, asked) => {
      const call = generics[at]?.node;
      types.names(type);
      for (const [parameter, argument] of call === undefined || asked !== call
        ? []
        : callees.given(call)) {
        types.give(parameter, argument, value);
      }
    },
  );
  // The object a function is called on through `call`, `apply` or `bind`.
  read(
    places.calls.flatMap(({ node: call, within }) => {
      const value = callees.receiver(call);
      return value === undefined ? [] : [{ value, within }];
    }),
    (type, one) => {
      add("erased", types.names(type), "", one);
    },
  );
  // A method that makes a text of what it is called on, and a conversion method called by
  // its name, which what the value is may declare without the value's type naming it.
  const receivers = places.calls.flatMap(({ node: call, within }) => {
    const callee = parenthesesRemoved(call.expression);
    if (!isPropertyAccessExpression(callee)) {
      return [];
    }
    const method = callee.name.text;
    const texts = TEXT_METHODS.has(method) && callees.outside(call);
    // A sort by a function of its own makes no text.
    return (texts && !(SORTS.has(method) && call.arguments.length > 0)) || isConversion(method)
      ? [{ value: callee.expression, within, method, texts }]
      : [];
  });
  read(receivers, (type, one, at) => {
    const { method = "", texts } = receivers[at] ?? {};
    const how =
      texts === true ? (method === LOCAL ? "local" : "text") : (`call ${method}` as const);
    add(how, types.top(type), `converted by ${method}`, one);
  });
}

/**
 * What code outside the analysis is given out of sight: all the value's names, converted
 * where the parameter says nothing of it, or is typed by a type parameter nothing constrains
 * that the result does not hand back, and otherwise maybe converted. The standard library
 * keeps to what its types say, so it hides only what the parameter's type leaves out, and a
 * container of it converts nothing it holds.
 */
function leftOutside<Brand>(
  types: Naming,
  project: ProjectView<Brand>,
  type: Type,
  argument: Argument | undefined,
  at: Node,
): { readonly how: How; readonly names: ReadonlySet<Name> } {
  const { declared, instantiated, signature } = argument ?? {};
  if (
    declared === undefined ||
    instantiated === undefined ||
    signature === undefined ||
    types.erases(declared)
  ) {
    return { how: "outside", names: types.names(type) };
  }
  const { queries } = project;
  const left = types.relate(type, instantiated, at);
  const result = queries.returnTypeOf(signature);
  const back =
    result === undefined || (result.isTypeParameter() && result.isThisType === true)
      ? NONE
      : types.handing(result);
  const path = signature.declaration?.path;
  const standard =
    path !== undefined && project.program.getSourceFileMetadata(path)?.isDefaultLibrary === true;
  const own = new Map(
    queries
      .signaturePartsOf(signature)
      .filter((part) => signature.typeParameters?.includes(part.id) === true)
      .map((part) => [types.parameter(part), queries.baseConstraintOf(part)] as const),
  );
  const written = [...types.names(declared)].filter((name) => name.startsWith(PARAMETER));
  const copied = types.maps(declared);
  const kept = written.some((name) => {
    const constraint = own.get(name);
    return own.has(name)
      ? (constraint === undefined || types.leavesOpen(constraint)) && (copied || !back.has(name))
      : !standard && !back.has(name);
  });
  if (kept || !standard) {
    return { how: kept ? "outside" : "erased", names: types.names(type) };
  }
  const contained = written.some((name) => !own.has(name));
  return { how: contained ? "erased" : "outside", names: left };
}

/** What each name leads to: the names that refer to it, and each type that holds one that does. */
function holders(
  held: Inventory,
  references: readonly Reference[],
): (name: Name) => readonly Name[] {
  const byId = new Map(held.symbols.map((symbol) => [symbol.id, symbol]));
  const referring = new Map<Name, Set<Name>>();
  for (const { from, to } of references) {
    if (byId.get(from)?.kind !== "file") {
      const known = referring.get(to) ?? new Set<Name>();
      referring.set(to, known.add(from));
    }
  }
  return (name) => {
    const symbol = byId.get(name);
    // A value holds its data and what its `toJSON` answers, not what its methods refer to.
    const holds =
      symbol !== undefined &&
      (symbol.kind === "class-member" ||
        symbol.kind === "type-member" ||
        memberComponent(symbol, byId) === SERIALIZED);
    return [...(referring.get(name) ?? []), ...(holds ? [symbol.parent] : [])];
  };
}

/** The names reached from `start` by `next`, `start` among them. */
export function closure(
  start: Iterable<Name>,
  next: (name: Name) => Iterable<Name>,
): ReadonlySet<Name> {
  const found = new Set(start);
  for (const name of found) {
    for (const one of next(name)) {
      found.add(one);
    }
  }
  return found;
}

/**
 * How the values of one project go from place to place, read once for every detector that
 * asks, and only as far as the names it asks for lead.
 */
interface Flow {
  /** Reads every place a value under one of the names, or one that holds it, comes to. */
  readonly reach: (names: Iterable<Name>) => void;
  readonly chains: AliasChains;
  readonly types: Naming;
  readonly taken: readonly Taken[];
  /** The names of what each class and interface of the program extends. */
  readonly bases: ReadonlyMap<Name, readonly Name[]>;
  /** The names of what extends each class and interface. */
  readonly derived: ReadonlyMap<Name, readonly Name[]>;
  /** The names of what goes where its type is lost. */
  readonly lost: ReadonlySet<Name>;
  /** The names of what is given where nobody can tell who calls a method of it by name. */
  readonly loose: ReadonlySet<Name>;
  /** The types a value whose type was lost is given back under. */
  readonly regained: () => readonly Type[];
  /** The names values under one can go by next. */
  readonly onward: (name: Name) => Iterable<Name>;
  /** The names of what holds a value under one. */
  readonly leads: (name: Name) => Iterable<Name>;
}

/** How many types are opened for those a value is given back under, at most. */
const OPENED = 20_000;

/**
 * The types a value whose type was lost is given back under: those of the places that take
 * a value whose own type says nothing and those a library outside the language answers with,
 * with what each holds, and for a type parameter each type that stands for it.
 */
function regainedTypes<Brand>(
  { project }: DetectorInput<Brand>,
  places: Places,
  callees: Callees,
  types: Naming,
): readonly Type[] {
  const { queries } = project;
  const answers = typesAt(
    project,
    [...places.calls, ...places.made]
      .map(({ node }) => node)
      .filter((node) => callees.library(node)),
  );
  const own = project.ownPaths();
  const typesIn = (type: Type, counts: (property: TSSymbol) => boolean): readonly Type[] =>
    queries
      .typesOfSymbols(queries.propertiesOf(type).filter(counts))
      .filter((one) => one !== undefined);
  const isOwn = ({ declarations }: TSSymbol): boolean =>
    declarations.some(({ path }) => own.has(path));
  // The types of a library lead to each other without an end, so only what the one that is
  // named holds is read, and what its methods answer at their calls.
  const isHeld = ({ declarations, flags }: TSSymbol): boolean =>
    (flags & SymbolFlags.Property) !== 0 &&
    declarations.every(
      ({ path }) => project.program.getSourceFileMetadata(path)?.isDefaultLibrary !== true,
    );
  const found = new Set<Type>();
  const pending = [
    ...[...types.regained.values()].flatMap((type) => [type, ...typesIn(type, isHeld)]),
    ...answers.filter((type) => type !== undefined),
  ];
  const seen = new Set<number>();
  for (let type = pending.pop(); type !== undefined; type = pending.pop()) {
    if (seen.has(type.id) || seen.size > OPENED) {
      continue;
    }
    seen.add(type.id);
    if (type.isTypeParameter()) {
      pending.push(...types.standing(type));
    } else if (type.isObjectType() && queries.targetOf(type).id !== type.id) {
      // What a generic holds is read once, as it is declared: a method of it may answer
      // the generic itself with other arguments, without an end.
      pending.push(queries.targetOf(type), ...queries.typeArguments(type));
    } else if (type.isObjectType()) {
      const results = queries
        .signaturesOf(type, SignatureKind.Call)
        .map((signature) => queries.returnTypeOf(signature));
      found.add(type);
      pending.push(
        ...queries.typeArguments(type),
        ...queries.aliasArgumentsOf(type),
        ...typesIn(type, isOwn),
        ...results.filter((one) => one !== undefined),
      );
    } else {
      pending.push(
        ...queries.partsOf(type),
        ...queries.constituents(type).filter((one) => one !== type),
      );
    }
  }
  return [...found];
}

const FLOWS = new WeakMap<ProjectSites, Flow>();

/** The flow of one project's values. */
export function flowOf<Brand>(input: DetectorInput<Brand>): Flow {
  const known = FLOWS.get(input.sites);
  if (known !== undefined) {
    return known;
  }
  const { project, held } = input;
  const chains = aliasChains(project, held);
  const places = placesOf(project, held, input.targetRoot, input.roots);
  const callees = calleesOf(
    input,
    chains,
    places.made.map((one) => one.node),
  );
  const classes = new Set(input.sites.classes.map((one) => one.id));
  const types = naming(project, chains, classes);
  const taken: Taken[] = [];
  const lost = new Set<Name>();
  const loose = new Set<Name>();
  takenIn(input, places, callees, types, (one) => {
    taken.push(one);
    const isLost = one.how === "erased";
    const isLoose =
      isLost || (one.how === "outside" && !one.detail.startsWith("passed to console."));
    for (const name of isLoose ? one.names : []) {
      loose.add(name);
      if (isLost) {
        lost.add(name);
      }
    }
  });
  const bases = new Map<Name, readonly Name[]>();
  const derived = new Map<Name, Name[]>();
  const named = [...places.types];
  typesAt(
    project,
    named.map(([, node]) => node),
  ).forEach((type, at) => {
    const [id, node] = named[at] ?? [];
    if (type === undefined || id === undefined || node === undefined) {
      return;
    }
    const extended = project.queries.baseTypes(type);
    const above = extended.flatMap((base) => [...types.top(base)]);
    bases.set(id, above);
    for (const base of above) {
      const extending = derived.get(base) ?? [];
      extending.push(id);
      derived.set(base, extending);
    }
    types.later(type, extended, () => {
      for (const name of extended.flatMap((base) => [...types.relate(type, base, node)])) {
        lost.add(name);
        loose.add(name);
      }
    });
  });
  const holding = holders(held, input.references);
  const onward = (name: Name): Iterable<Name> => [
    ...(types.edges.get(name) ?? []),
    ...(bases.get(name) ?? []),
  ];
  const leads = (name: Name): Iterable<Name> => [...holding(name), ...types.within(name)];
  const parents = new Map(held.symbols.map((symbol) => [symbol.id, symbol.parent]));
  const met = new Set<Name>();
  let regained: readonly Type[] | undefined;
  const flow: Flow = {
    reach: (names) => {
      for (const name of names) {
        met.add(name);
      }
      // What is read of one name may lead on from another that was met before.
      for (let more = true; more;) {
        more = false;
        for (const name of met) {
          more = types.meet(name) || more;
          // A type that answers a value, or extends one that does, is compared for it too.
          const around = [...(derived.get(name) ?? []), parents.get(name) ?? name];
          for (const next of [...onward(name), ...leads(name), ...around]) {
            met.add(next);
          }
        }
      }
    },
    chains,
    types,
    taken,
    bases,
    derived,
    lost,
    loose,
    regained: () => (regained ??= regainedTypes(input, places, callees, types)),
    onward,
    leads,
  };
  FLOWS.set(input.sites, flow);
  return flow;
}
