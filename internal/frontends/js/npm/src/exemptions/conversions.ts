/**
 * The uses of a conversion method that no line names: `toJSON`, `toString` and their kin,
 * which the language or a serializer calls on a value. No value is followed. Every place a
 * value goes to is read once, with the type the value has and the type the place expects,
 * each as the names it is spelled by. A conversion uses the methods of what the value's
 * names stand for. Where a name gives way to another, values under the second can be the
 * first's, and where it gives way to `any`, `unknown`, `object` or `{}`, nobody can say who
 * converts them.
 */

import {
  canHaveDecorators,
  isArrayLiteralExpression,
  isArrowFunction,
  isAsExpression,
  isBinaryExpression,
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
  type NewExpression,
  type Node,
} from "@typescript/native/ast";
import {
  ObjectFlags,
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
import { nodeKey, type Inventory, type InventorySymbol } from "../inventory.ts";
import { relativePath } from "../paths.ts";
import { isComponentFile, renderPosition } from "../position.ts";
import type { Reference } from "../references.ts";
import type { ProjectView } from "../session.ts";
import { parenthesesRemoved } from "../unwrap.ts";
import { calleesOf, type Argument, type Callees } from "./callees.ts";
import type { DetectorInput, Evidence } from "./lifecycle.ts";

/** The method a serializer calls on each value that carries one. */
const SERIALIZED = "toJSON";

/** The method an array's own `toLocaleString` calls on each element. */
const LOCAL = "toLocaleString";

/** The methods the language calls to make a text or a number of an object. */
const TEXTUAL: ReadonlySet<string> = new Set([
  "toString",
  LOCAL,
  "valueOf",
  "[Symbol.toPrimitive]",
]);

/** Whether a conversion calls methods of a name. */
const isConversion = (name: string): boolean => name === SERIALIZED || TEXTUAL.has(name);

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

/** How many types one type's names are read from, or how many pairs one comparison opens, at most. */
const BUDGET = 4096;

/** How deep the parts of two types are compared; what lies deeper counts as erased. */
const COMPARED = 6;

/** What a value under a name can be, spelled by the checker's or the inventory's identifier. */
type Name = string;

/**
 * `text` calls the textual methods but `toLocaleString`, `local` that one too, `serialized`
 * `toJSON`, `call` the one it names, `outside` may do all, `erased` hides who does.
 */
type How = "text" | "local" | "serialized" | "outside" | "erased" | `call ${string}`;

/** What a place does with the values it is given. */
interface Taken {
  readonly how: How;
  readonly names: ReadonlySet<Name>;
  readonly detail: string;
  readonly at: Node;
  /** The declaration the place is written in. */
  readonly within: string;
}

/** What the uses of the conversion methods of one project come to. */
interface Converted {
  /** Each use, recorded at the first place of each declaration that makes it. */
  readonly used: readonly Evidence[];
  /** Each method a value of which loses its type where nobody can say who converts it. */
  readonly erased: ReadonlySet<string>;
}

/** The names of each type of one project, and how one type's names give way to another's. */
interface Naming {
  /** Every name a type is spelled by, its arguments' and its parts' included. */
  names(type: Type): ReadonlySet<Name>;
  /** The names of what a value of the type is, and of its elements where it is an array. */
  top(type: Type): ReadonlySet<Name>;
  /** Whether a type says nothing of the values it is given. */
  erases(type: Type): boolean;
  /** Whether a type erases what it is given, or is a list of what does. */
  leavesOpen(type: Type): boolean;
  /** The names one type hands on as they are: its constituents', its arguments' and a function's. */
  given(type: Type): ReadonlySet<Name>;
  /** Whether a type is written over a mapped type, which copies what it is given. */
  maps(type: Type): boolean;
  /** The name of one type parameter. */
  parameter(type: Type): Name;
  /** Reads a value of `source` going to a place of `target`; answers the names of what is lost there. */
  relate(source: Type, target: Type): ReadonlySet<Name>;
  readonly edges: ReadonlyMap<Name, ReadonlySet<Name>>;
  /** What each type that was given to a place holds, by the name the type goes by there. */
  readonly wholes: ReadonlyMap<Name, ReadonlySet<Name>>;
}

/** The names a type gives itself, and the types it is spelled from. */
interface Spelled {
  readonly own: readonly Name[];
  readonly from: readonly Type[];
}

const NONE: ReadonlySet<Name> = new Set();

const PARAMETER = "parameter ";

function naming<Brand>(project: ProjectView<Brand>, chains: AliasChains): Naming {
  const { queries } = project;
  const own = project.ownPaths();
  const edges = new Map<Name, Set<Name>>();
  const allNames = new Map<number, ReadonlySet<Name>>();
  const topNames = new Map<number, ReadonlySet<Name>>();
  const related = new Map<string, ReadonlySet<Name>>();
  const spellings = new Map<number, Spelled>();
  const wholes = new Map<Name, ReadonlySet<Name>>();

  const edge = (from: Iterable<Name>, to: Iterable<Name>): void => {
    const targets = [...to];
    for (const name of from) {
      const known = edges.get(name) ?? new Set<Name>();
      edges.set(name, known);
      for (const target of targets) {
        if (target !== name) {
          known.add(target);
        }
      }
    }
  };
  /** A type parameter's name, by its symbol: the checker copies the one of a method that answers `this`. */
  const parameterName = (type: Type): Name =>
    `${PARAMETER}${String(queries.symbolOfType(type)?.id ?? type.id)}`;
  const symbolNames = (symbol: TSSymbol): readonly Name[] => {
    const ids = chains.declarationsOf(symbol);
    return ids.length > 0 ? ids : [`symbol ${String(symbol.id)}`];
  };
  const isErased = (type: Type): boolean =>
    (type.flags & (TypeFlags.Any | TypeFlags.Unknown | TypeFlags.NonPrimitive)) !== 0;
  /** Whether an object type has no member of its own, as `{}` and the global `Object` have none. */
  const erases = (type: Type): boolean => {
    if (isErased(type)) {
      return true;
    }
    if (!type.isObjectType() || type.isTypeReference()) {
      return false;
    }
    const symbol = queries.symbolOfType(type);
    return symbol?.name === "Object" && !symbol.declarations.some(({ path }) => own.has(path))
      ? true
      : (type.objectFlags & ObjectFlags.Anonymous) !== 0 &&
          (symbol === undefined || (symbol.flags & SymbolFlags.TypeLiteral) !== 0) &&
          queries.propertiesOf(type).length === 0 &&
          queries.signaturesOf(type, SignatureKind.Call).length === 0 &&
          queries.signaturesOf(type, SignatureKind.Construct).length === 0 &&
          queries.indexInfosOf(type).length === 0;
  };
  /** The class or interface a type is an instance of; the type of the class itself is none. */
  const instanceOf = (type: Type): TSSymbol | undefined => {
    if (
      !type.isObjectType() ||
      (type.objectFlags & (ObjectFlags.ClassOrInterface | ObjectFlags.Reference)) === 0
    ) {
      return undefined;
    }
    const symbol = queries.symbolOfType(type);
    return symbol !== undefined &&
      (symbol.flags & (SymbolFlags.Class | SymbolFlags.Interface)) !== 0
      ? symbol
      : undefined;
  };
  /** Whether the inventory holds a symbol's declaration, or it is another program's. */
  const isKnown = (symbol: TSSymbol): boolean =>
    chains.declarationsOf(symbol).length > 0 ||
    !symbol.declarations.some(({ path }) => own.has(path));
  const isList = (type: Type): boolean => type.isTupleType() || queries.isArray(type);

  /** The names a type's own symbol gives it, and the types it is spelled from besides, read once. */
  const spelled = (type: Type): Spelled => {
    let known = spellings.get(type.id);
    if (known === undefined) {
      known = spelling(type);
      spellings.set(type.id, known);
      bind(type);
    }
    return known;
  };
  const spelling = (type: Type): Spelled => {
    if ((type.flags & (TypeFlags.Primitive | TypeFlags.Never)) !== 0 || isErased(type)) {
      return { own: [], from: [] };
    }
    if (type.isTypeParameter()) {
      const constraint = type.isThisType === true ? queries.constraintOf(type) : undefined;
      return type.isThisType === true
        ? { own: [], from: constraint === undefined ? [] : [constraint] }
        : { own: [parameterName(type)], from: [] };
    }
    const alias = queries.aliasSymbolOf(type);
    const aliased = alias === undefined ? [] : symbolNames(alias);
    // An alias the inventory does not hold may stand for what surrounds it, so it is opened.
    if (alias !== undefined && chains.declarationsOf(alias).length > 0) {
      return { own: aliased, from: [...queries.aliasArgumentsOf(type)] };
    }
    if (type.isUnionType() || type.isIntersectionType()) {
      return { own: aliased, from: queries.constituents(type) };
    }
    if (!type.isObjectType()) {
      return { own: aliased, from: queries.partsOf(type) };
    }
    if (isList(type)) {
      return { own: aliased, from: queries.typeArguments(type) };
    }
    const instance = instanceOf(type);
    if (instance !== undefined && isKnown(instance)) {
      return { own: [...aliased, ...symbolNames(instance)], from: queries.typeArguments(type) };
    }
    // A type with no name of its own goes by where it is written, and what it holds is read.
    const symbol = queries.symbolOfType(type);
    const itself = symbol === undefined ? aliased : [...aliased, `symbol ${String(symbol.id)}`];
    if ((type.objectFlags & ObjectFlags.Mapped) !== 0) {
      return { own: itself, from: [...queries.partsOf(type), ...queries.aliasArgumentsOf(type)] };
    }
    const properties = queries.propertiesOf(type);
    return {
      own: [...itself, ...properties.flatMap(converting)],
      from: [
        ...queries.typesOfSymbols(properties).filter((one): one is Type => one !== undefined),
        ...queries.indexInfosOf(type).map((info) => info.valueType),
        ...queries
          .signaturesOf(type, SignatureKind.Call)
          .flatMap((signature) => [
            ...signature.parameters.map((_one, at) => queries.typeAtPosition(signature, at)),
            ...[queries.returnTypeOf(signature)].filter((one) => one !== undefined),
          ]),
      ],
    };
  };
  /** The declarations of a conversion method an object type with no name declares. */
  const converting = (property: TSSymbol): readonly Name[] =>
    isConversion(property.name) ? chains.declarationsOf(property) : [];

  /** The types a class or an interface of the target is given stand for its type parameters inside it. */
  const bind = (type: Type): void => {
    if (!type.isObjectType() || !type.isTypeReference() || isList(type)) {
      return;
    }
    const given = queries.typeArguments(type);
    const symbol = instanceOf(type);
    if (!symbol?.declarations.some(({ path }) => own.has(path))) {
      return;
    }
    const parameters = queries.typeArguments(queries.targetOf(type));
    given.forEach((argument, at) => {
      const parameter = parameters[at];
      if (parameter?.isTypeParameter() === true && parameter.id !== argument.id) {
        edge(top(argument), top(parameter));
      }
    });
  };
  const read = (start: Type, next: (type: Type) => Spelled): ReadonlySet<Name> => {
    const found = new Set<Name>();
    const seen = new Set([start.id]);
    const pending = [start];
    for (const type of pending) {
      const { own: named, from } = next(type);
      named.forEach((name) => found.add(name));
      for (const one of from) {
        if (!seen.has(one.id) && seen.size < BUDGET) {
          seen.add(one.id);
          pending.push(one);
        }
      }
    }
    return found.size === 0 ? NONE : found;
  };
  const names = (type: Type): ReadonlySet<Name> => {
    let known = allNames.get(type.id);
    if (known === undefined) {
      known = read(type, spelled);
      allNames.set(type.id, known);
    }
    return known;
  };
  const top = (type: Type): ReadonlySet<Name> => {
    let known = topNames.get(type.id);
    if (known === undefined) {
      known = read(type, (one) => {
        if (one.isUnionType() || one.isIntersectionType()) {
          return { own: [], from: queries.constituents(one) };
        }
        const { own: named, from } = spelled(one);
        // A type not worked out yet, as `Awaited<T>` or `T[K]`, is what it is made of.
        const inside = !one.isObjectType() || isList(one);
        return { own: named, from: inside ? from : [] };
      });
      topNames.set(type.id, known);
    }
    return known;
  };

  const given = (type: Type): ReadonlySet<Name> =>
    read(type, (one) => {
      const { own: named, from } = spelled(one);
      const open =
        one.isObjectType() &&
        !isList(one) &&
        instanceOf(one) === undefined &&
        (one.objectFlags & ObjectFlags.Mapped) === 0;
      return {
        own: named,
        from: !open
          ? from
          : queries
              .signaturesOf(one, SignatureKind.Call)
              .flatMap((signature) => [
                ...signature.parameters.map((_one, at) => queries.typeAtPosition(signature, at)),
                ...[queries.returnTypeOf(signature)].filter((result) => result !== undefined),
              ]),
      };
    });

  /** Whether a type says nothing of a part of it. */
  const hides = (type: Type): boolean => {
    let open = false;
    read(type, (one) => {
      open ||= erases(one);
      return spelled(one);
    });
    return open;
  };

  /** Whether one type is left out of a comparison: it is no object, or the other says all it says. */
  const plain = (type: Type): boolean =>
    (type.flags & (TypeFlags.Primitive | TypeFlags.Never)) !== 0 || isErased(type);
  let opened = 0;
  const relate = (source: Type, target: Type, depth = 0): ReadonlySet<Name> => {
    if (source.id === target.id || plain(source)) {
      return NONE;
    }
    opened = depth === 0 ? 0 : opened + 1;
    const key = `${String(source.id)}>${String(target.id)}`;
    const known = related.get(key);
    if (known !== undefined) {
      return known;
    }
    related.set(key, NONE);
    const lost = compare(source, target, depth);
    related.set(key, lost);
    return lost;
  };
  const joined = (sets: readonly ReadonlySet<Name>[]): ReadonlySet<Name> => {
    const [first = NONE, ...others] = sets.filter((one) => one.size > 0);
    return others.length === 0 ? first : new Set([first, ...others].flatMap((one) => [...one]));
  };
  const lostBeside = (
    parts: readonly (readonly [Type, Type])[],
    depth: number,
  ): ReadonlySet<Name> => joined(parts.map(([from, to]) => relate(from, to, depth + 1)));
  const compare = (source: Type, target: Type, depth: number): ReadonlySet<Name> => {
    if (erases(target)) {
      return names(source);
    }
    if ((target.flags & (TypeFlags.Primitive | TypeFlags.Never)) !== 0) {
      return NONE;
    }
    if (depth > COMPARED || opened > BUDGET) {
      return names(source);
    }
    if (source.isUnionType()) {
      return lostBeside(
        queries.constituents(source).map((one) => [one, target] as const),
        depth,
      );
    }
    if (target.isUnionType()) {
      const places = queries.constituents(target).filter((one) => !plain(one) || isErased(one));
      const same = places.find(
        (one) =>
          one.id === source.id ||
          (source.isObjectType() &&
            one.isObjectType() &&
            queries.targetOf(one).id === queries.targetOf(source).id),
      );
      return lostBeside(
        (same === undefined ? places : [same]).map((one) => [source, one] as const),
        depth,
      );
    }
    if (target.isIntersectionType()) {
      return lostBeside(
        queries.constituents(target).map((one) => [source, one] as const),
        depth,
      );
    }
    const [is, holds] = [top(source), names(source)];
    edge(is, top(target));
    if (holds.size > is.size) {
      const itself = `whole ${String(source.id)}`;
      wholes.set(itself, holds);
      edge([itself], top(target));
    }
    if (target.isTypeParameter() || source.isTypeParameter()) {
      const constraint = queries.baseConstraintOf(target.isTypeParameter() ? target : source);
      if (constraint === undefined || constraint.isTypeParameter() || erases(constraint)) {
        return NONE;
      }
      if (source.isTypeParameter() && !target.isTypeParameter()) {
        const lost = relate(constraint, target, depth + 1);
        // What the constraint calls `unknown` is known of no value the parameter stands for.
        return hides(constraint) ? joined([lost, names(source)]) : lost;
      }
      // A type parameter keeps the type it stands for, whatever its constraint leaves out.
      relate(source, constraint, depth + 1);
      return NONE;
    }
    if (!(source.isObjectType() || source.isIntersectionType()) || !target.isObjectType()) {
      return NONE;
    }
    const given = queries.typeArguments(source);
    const taken = queries.typeArguments(target);
    if (queries.targetOf(source).id === queries.targetOf(target).id) {
      return lostBeside(
        given.flatMap((one, at) => {
          const to = taken[at];
          return to === undefined ? [] : [[one, to] as const];
        }),
        depth,
      );
    }
    const pairs: (readonly [Type, Type])[] = [];
    // Of two generics that differ, as an array and an iterable, an argument of the one is
    // lost only where no argument of the other keeps it.
    const places = taken.filter((one) => !plain(one) || isErased(one));
    const foreign = [source, target].every(
      (one) =>
        isList(one) ||
        queries.symbolOfType(one)?.declarations.every(({ path }) => !own.has(path)) === true,
    );
    const beside = given.flatMap((one) => {
      const lost = places.map((to) => relate(one, to, depth + 1));
      return taken.length === 0 && foreign && instanceOf(target) !== undefined
        ? [names(one)]
        : lost.some((each) => each.size === 0)
          ? []
          : lost;
    });
    for (const kind of [SignatureKind.Call, SignatureKind.Construct]) {
      pairs.push(
        ...calledAs(queries.signaturesOf(source, kind), queries.signaturesOf(target, kind)),
      );
    }
    const [indexed] = queries.indexInfosOf(target);
    if (indexed !== undefined) {
      const data = queries
        .propertiesOf(source)
        .filter((property) => (property.flags & SymbolFlags.Property) !== 0);
      const values = [
        ...queries.typesOfSymbols(data),
        ...queries.indexInfosOf(source).map((info) => info.valueType),
      ];
      pairs.push(
        ...values.flatMap((one) => (one === undefined ? [] : [[one, indexed.valueType] as const])),
      );
    }
    if (!foreign) {
      const held = new Map(queries.propertiesOf(source).map((one) => [one.escapedName, one]));
      const met = queries.propertiesOf(target).flatMap((to) => {
        const from = held.get(to.escapedName);
        return from === undefined || from.id === to.id ? [] : [[from, to] as const];
      });
      const types = queries.typesOfSymbols(met.flat());
      met.forEach((_pair, at) => {
        const [from, to] = [types[at * 2], types[at * 2 + 1]];
        if (from !== undefined && to !== undefined) {
          pairs.push([from, to]);
        }
      });
    }
    return joined([lostBeside(pairs, depth), ...beside]);
  };
  /**
   * What goes where when a function of one type stands for one of another: arguments in,
   * results out. The overloads of the two are taken in their order.
   */
  const calledAs = (
    sources: readonly Signature[],
    targets: readonly Signature[],
  ): readonly (readonly [Type, Type])[] =>
    targets.flatMap((to, index) => {
      const from = sources[Math.min(index, sources.length - 1)];
      if (from === undefined) {
        return [];
      }
      const results = [queries.returnTypeOf(from), queries.returnTypeOf(to)] as const;
      return [
        ...from.parameters
          .slice(0, to.parameters.length)
          .map(
            (_one, at) =>
              [queries.typeAtPosition(to, at), queries.typeAtPosition(from, at)] as const,
          ),
        ...(results[0] === undefined || results[1] === undefined
          ? []
          : [[results[0], results[1]] as const]),
      ];
    });
  return {
    names,
    top,
    erases,
    given,
    leavesOpen: (type) =>
      erases(type) || (isList(type) && queries.typeArguments(type).some((one) => erases(one))),
    maps: (type) => {
      let mapped = false;
      read(type, (one) => {
        mapped ||= one.isObjectType() && (one.objectFlags & ObjectFlags.Mapped) !== 0;
        return spelled(one);
      });
      return mapped;
    },
    parameter: parameterName,
    relate: (source, target) => relate(source, target),
    edges,
    wholes,
  };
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
   * it copies into, and a default no type is written for, beside the name it is given.
   */
  readonly copied: readonly Placed[];
  /** What a `for…of` over a target declared elsewhere iterates, each beside that target. */
  readonly iterated: readonly Placed[];
  /** The parts of an expression the checker makes one type of, each beside the whole. */
  readonly united: readonly Placed[];
  /** The answers of a function that writes no result type, each beside what names the function. */
  readonly answered: readonly Placed[];
  /** What code out of sight reads: a class with a decorator, a component file's names, a root's value. */
  readonly shown: readonly Placed<Node>[];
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
      ? [node.left, node.right]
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

/** What a function that writes no result type answers and yields, where it does so more than once. */
function answersOf(fn: Node): readonly Expression[] {
  if (!isFunctionLikeDeclaration(fn) || fn.type !== undefined || fn.body === undefined) {
    return [];
  }
  const found: Expression[] = [];
  const visit = (node: Node): void => {
    if ((isReturnStatement(node) || isYieldExpression(node)) && node.expression !== undefined) {
      found.push(node.expression);
    }
    if (!isFunctionLikeDeclaration(node)) {
      node.forEachChild(visit);
    }
  };
  fn.body.forEachChild(visit);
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
    copied: [] as Placed[],
    iterated: [] as Placed[],
    united: [] as Placed[],
    answered: [] as Placed[],
    shown: [] as Placed<Node>[],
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
        node.name !== undefined
      ) {
        found.types.set(id, node.name);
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
    if (!isCallExpression(parent) || parent.expression === whole) {
      return erased;
    }
    if (callees.serializer(parent) !== undefined) {
      return new Set(["serialized"]);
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

/** Every place one project's values go to, read for what it does with the names they go by. */
function takenIn<Brand>(
  input: DetectorInput<Brand>,
  places: Places,
  callees: Callees,
  types: Naming,
): readonly Taken[] {
  const { project } = input;
  const { queries } = project;
  const taken: Taken[] = [];
  const add = (
    how: How,
    named: ReadonlySet<Name>,
    detail: string,
    { value: at, within }: Placed<Node>,
  ): void => {
    if (named.size > 0) {
      taken.push({ how, names: named, detail, at, within });
    }
  };
  const read = (
    placed: readonly Placed<Node>[],
    each: (type: Type, placed: Placed<Node>, at: number, node: Node) => void,
  ): void => {
    const nodes = placed.flatMap((one, at) =>
      [one.value, ...besides(one.value)].map((node) => ({ node, one, at })),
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
  const beside = (placed: readonly Placed[]): (Type | undefined)[] =>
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
  read(places.copied, (type, one, at) => {
    const target = into[at];
    if (target !== undefined) {
      add("erased", types.relate(type, target), "", one);
    }
  });
  const targets = beside(places.iterated);
  read(places.iterated, (type, one, at) => {
    const target = targets[at];
    // An iterable hands on what its type arguments name, whichever of them it is.
    const elements = queries.constituents(type).flatMap((part) => queries.typeArguments(part));
    if (target === undefined || elements.length === 0) {
      add("erased", types.names(type), "", one);
      return;
    }
    for (const element of elements) {
      add("erased", types.relate(element, target), "", one);
    }
  });
  const unions = beside(places.united);
  read(places.united, (type, one, at) => {
    const whole = unions[at];
    const listed = one.other !== undefined && isArrayLiteralExpression(one.other);
    const element = listed && whole !== undefined ? queries.typeArguments(whole)[0] : whole;
    const parts = isSpreadElement(one.value.parent) ? queries.typeArguments(type) : [type];
    if (element !== undefined) {
      for (const part of parts) {
        add("erased", types.relate(part, element), "", one);
      }
    }
  });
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
  read(places.answered, (type, one, at) => {
    for (const result of answersIn(functions[at])) {
      add("erased", types.relate(type, result), "", one);
    }
  });
  read(places.shown, (type, one) => {
    for (const part of [type, ...answersIn(type)]) {
      add("erased", types.names(part), "", one);
    }
  });
  const contexts = queries.contextualTypes(places.typed.map((one) => one.value));
  // A literal handed over whole is read where it goes, so its parts need no place there.
  const literals = places.typed.map((one) => literalAround(one.value));
  const whole = queries.contextualTypes(literals.flatMap((literal) => literal ?? []));
  let next = 0;
  const around = literals.map((literal) => (literal === undefined ? undefined : whole[next++]));
  read(places.typed, (type, one, at) => {
    const context = contexts[at];
    const outer = around[at];
    if (context !== undefined && (outer === undefined || !types.erases(outer))) {
      add("erased", types.relate(type, context), "", one);
    }
  });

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
  read(passed, (valued, one, at, from) => {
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
        const { how, names } = leftOutside(types, project, type, argument);
        add(how, names, `passed to ${callee}`, one);
      }
      return;
    }
    const declared = argument?.declared;
    const meant = parameterAt(project, argument?.signature, argument?.place ?? 0);
    const [taking] = meant?.behind === true ? typesAt(project, [meant.name]) : [];
    if (taking !== undefined && !types.erases(taking)) {
      add("erased", types.relate(type, taking), "", one);
    }
    const hidden = taking !== undefined && types.erases(taking);
    if (declared !== undefined && !types.erases(declared) && !hidden) {
      add("erased", types.relate(type, declared), "", one);
      // A type argument the call writes may say less than the value it is given.
      if (argument?.instantiated !== undefined && argument.instantiated.id !== declared.id) {
        add("erased", types.relate(type, argument.instantiated), "", one);
      }
      return;
    }
    for (const how of fate(argument?.signature, argument?.place ?? 0)) {
      add(how, how === "text" ? types.top(type) : types.names(type), `passed to ${callee}`, one);
    }
  });
  // What each generic the program makes or is answered stands for inside the generic.
  const generics = [...places.calls, ...places.made].flatMap(({ node, within }) => {
    const generic = callees.generic(node);
    // A class that writes no constructor has none to name the file by.
    const path = generic?.declaration?.path;
    return generic === undefined || (path !== undefined && !project.ownPaths().has(path))
      ? []
      : [{ value: node, within, generic }];
  });
  read(generics, (type, one, at) => {
    const generic = generics[at]?.generic;
    const answer = generic === undefined ? undefined : queries.returnTypeOf(generic);
    types.names(type);
    if (answer !== undefined && !types.erases(answer)) {
      add("erased", types.relate(type, answer), "", one);
    }
  });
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
  return taken;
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
  const result = queries.returnTypeOf(signature);
  const back =
    result === undefined || (result.isTypeParameter() && result.isThisType === true)
      ? NONE
      : types.given(result);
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
  return { how: contained ? "erased" : "outside", names: types.relate(type, instantiated) };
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
function closure(start: Iterable<Name>, next: (name: Name) => Iterable<Name>): ReadonlySet<Name> {
  const found = new Set(start);
  for (const name of found) {
    for (const one of next(name)) {
      found.add(one);
    }
  }
  return found;
}

/** How many places may use one method before others used by the same places are recorded by it. */
const MANY = 64;

/** The uses of the conversion methods of one project's declarations. */
function convertedIn<Brand>(input: DetectorInput<Brand>): Converted {
  const { project, held, targetRoot } = input;
  const byId = new Map(held.symbols.map((symbol) => [symbol.id, symbol]));
  /** The name a conversion calls a member by, on an instance or on the class itself. */
  const called = (symbol: InventorySymbol): string =>
    (memberComponent(symbol, byId) ?? "").replace(/:static$/u, "");
  const methods = held.symbols.filter((symbol) => isConversion(called(symbol)));
  if (methods.length === 0) {
    return { used: [], erased: NONE };
  }
  const chains = aliasChains(project, held);
  const places = placesOf(project, held, targetRoot, input.roots);
  const callees = calleesOf(
    input,
    chains,
    places.made.map((one) => one.node),
  );
  const types = naming(project, chains);
  const taken = takenIn(input, places, callees, types);

  const lost = new Set<Name>();
  const bases = new Map<Name, readonly Name[]>();
  const typeNames = [...places.types];
  typesAt(
    project,
    typeNames.map(([, node]) => node),
  ).forEach((type, at) => {
    const id = typeNames[at]?.[0];
    if (type !== undefined && id !== undefined) {
      const extended = project.queries.baseTypes(type);
      bases.set(id, [...extended.flatMap((base) => [...types.top(base)])]);
      for (const base of extended) {
        types.relate(type, base).forEach((name) => lost.add(name));
      }
    }
  });
  const derived = new Map<Name, Name[]>();
  for (const [id, of] of bases) {
    for (const base of of) {
      const known = derived.get(base) ?? [];
      known.push(id);
      derived.set(base, known);
    }
  }
  const byName = new Map<Name, Taken[]>();
  for (const one of taken) {
    for (const name of one.names) {
      if (one.how === "erased") {
        lost.add(name);
      } else {
        const known = byName.get(name) ?? [];
        known.push(one);
        byName.set(name, known);
      }
    }
  }
  const holding = holders(held, input.references);
  const within = new Map<Name, Name[]>();
  for (const [whole, parts] of types.wholes) {
    for (const part of parts) {
      const known = within.get(part) ?? [];
      known.push(whole);
      within.set(part, known);
    }
  }
  const leads = (name: Name): Iterable<Name> => [...holding(name), ...(within.get(name) ?? [])];
  const onward = (name: Name): Iterable<Name> => [
    ...(types.edges.get(name) ?? []),
    ...(bases.get(name) ?? []),
  ];
  const declaring = new Map(
    methods.flatMap((symbol) =>
      symbol.static ? [] : [[`${symbol.parent} ${called(symbol)}`, symbol] as const],
    ),
  );
  const erased = new Set<string>();
  const read = new Map<InventorySymbol, ReadonlyMap<string, Taken>>();
  const usesOf = (symbol: InventorySymbol): ReadonlyMap<string, Taken> => {
    const known = read.get(symbol);
    if (known !== undefined) {
      return known;
    }
    const name = called(symbol);
    // A type that does not declare the method itself has its base's. A class's own type
    // goes by the methods it declares.
    const owners = closure(symbol.static ? [] : [symbol.parent], (one) =>
      (derived.get(one) ?? []).filter((id) => !declaring.has(`${id} ${name}`)),
    );
    const is = closure([symbol.id, ...owners], onward);
    const holds = closure(is, (one) => [...onward(one), ...leads(one)]);
    const asked = new Set<How>([
      "outside",
      `call ${name}`,
      ...(name === SERIALIZED
        ? (["serialized"] as const)
        : name === LOCAL
          ? (["local"] as const)
          : (["text", "local"] as const)),
    ]);
    const uses = new Map<string, Taken>();
    for (const one of holds) {
      if (lost.has(one)) {
        erased.add(symbol.id);
      }
      for (const at of byName.get(one) ?? []) {
        // A text is made of the value itself, the others reach what it holds.
        if (asked.has(at.how) && (is.has(one) || at.how === "outside" || at.how === "serialized")) {
          const key = `${at.detail} ${at.within}`;
          uses.set(key, uses.get(key) ?? at);
        }
      }
    }
    read.set(symbol, uses);
    return uses;
  };
  const alike = new Map<string, string>();
  const used = methods.flatMap((symbol): readonly Evidence[] => {
    // What uses the method a class overrides uses the class's own by the override.
    const above = symbol.static
      ? []
      : [...closure([symbol.parent], (one) => bases.get(one) ?? [])].flatMap((id) => {
          const one = declaring.get(`${id} ${called(symbol)}`);
          return one === undefined || one === symbol ? [] : [usesOf(one)];
        });
    const uses = [...usesOf(symbol)].filter(([key]) => !above.some((one) => one.has(key)));
    // Many methods that very many places use alike are recorded by the first of them.
    const all = uses.length > MANY ? uses.map(([key]) => key).join("\n") : "";
    const first = alike.get(all);
    alike.set(all, first ?? symbol.id);
    return (all !== "" && first !== undefined ? uses.slice(0, 1) : uses).map(
      ([, { detail, at, within: whileLive }]) => ({
        id: symbol.id,
        detail,
        site: renderPosition(at.getSourceFile(), targetRoot, at.getStart()),
        whileLive: all === "" ? whileLive : (first ?? whileLive),
      }),
    );
  });
  const live = new Set(used.map((one) => one.id));
  return { used, erased: new Set([...erased].filter((id) => !live.has(id))) };
}

/**
 * The serialization-contract detector: each use of a conversion method, and, holding
 * nothing, each method a value of whose type goes where nobody can tell who converts it.
 */
export function serializationContract<Brand>(input: DetectorInput<Brand>): readonly Evidence[] {
  const { used, erased } = convertedIn(input);
  const positions = new Map(input.held.symbols.map((symbol) => [symbol.id, symbol.position]));
  return [
    ...used,
    ...[...erased].flatMap((id) => {
      const site = positions.get(id);
      return site === undefined
        ? []
        : [{ id, detail: "converted where its type is lost", site, erased: true as const }];
    }),
  ];
}
