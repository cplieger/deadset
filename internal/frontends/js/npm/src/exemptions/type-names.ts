/**
 * The names the values of a program go by. A type is spelled by the names it is written
 * from, and where a value of one type goes to a place of another, the names of the one
 * give way to those of the other: values under the second can be the first's.
 */

import type { Node } from "@typescript/native/ast";
import {
  ObjectFlags,
  SignatureKind,
  SymbolFlags,
  TypeFlags,
  type Signature,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import { type AliasChains } from "../alias-chain.ts";
import type { ProjectView } from "../session.ts";

/** The method a serializer calls on each value that carries one. */
export const SERIALIZED = "toJSON";

/** The method an array's own `toLocaleString` calls on each element. */
export const LOCAL = "toLocaleString";

/** The methods the language calls to make a text or a number of an object. */
const TEXTUAL: ReadonlySet<string> = new Set([
  "toString",
  LOCAL,
  "valueOf",
  "[Symbol.toPrimitive]",
]);

/** Whether a conversion calls methods of a name. */
export const isConversion = (name: string): boolean => name === SERIALIZED || TEXTUAL.has(name);

/** How many types one type's names are read from, or how many pairs one comparison opens, at most. */
const BUDGET = 4096;

/** How deep the parts of two types are compared; what lies deeper counts as erased. */
const COMPARED = 6;

/** What a value under a name can be, spelled by the checker's or the inventory's identifier. */
export type Name = string;

/** A type whose values go to a place of another, as one comparison meets the two. */
export interface Pair {
  readonly source: Type;
  readonly target: Type;
  /** The comparisons of larger types this one is a part of. */
  readonly within: Set<Pair>;
  /** Where values of the one are handed over as the other: the first place of each file. */
  readonly at: Map<string, Node>;
  /** The names of what is lost there. */
  lost: ReadonlySet<Name>;
}

/** The names of each type of one project, and how one type's names give way to another's. */
export interface Naming {
  /** Every name a type is spelled by, its arguments' and its parts' included. */
  names(type: Type): ReadonlySet<Name>;
  /** The names of what a value of the type is, and of its elements where it is an array. */
  top(type: Type): ReadonlySet<Name>;
  /** Whether a type says nothing of the values it is given. */
  erases(type: Type): boolean;
  /** Whether a type erases what it is given, or is a list of what does. */
  leavesOpen(type: Type): boolean;
  /** The names one type hands on as they are: its constituents', its arguments' and a function's. */
  handing(type: Type): ReadonlySet<Name>;
  /** Whether a type is written over a mapped type, which copies what it is given. */
  maps(type: Type): boolean;
  /** The name of one type parameter. */
  parameter(type: Type): Name;
  /** Reads a value of `source` going to a place of `target` at `at`; answers the names of what is lost there. */
  relate(source: Type, target: Type, at: Node): ReadonlySet<Name>;
  /** The comparisons a value of each class of the program is met in, by the class. */
  readonly given: ReadonlyMap<Name, readonly Pair[]>;
  /** The types of the places that take values under each name, a generic as it is declared. */
  readonly under: ReadonlyMap<Name, ReadonlySet<Type>>;
  /** The types of the places that take a value whose own type says nothing. */
  readonly regained: ReadonlyMap<number, Type>;
  /**
   * Puts off reading a value of `type` that goes to `places` until a name of one of them is
   * met: a function takes what its place hands it. What a program does with a value that
   * no method in question can be a part of is never read.
   */
  later(type: Type, places: readonly (Type | undefined)[], read: () => void): void;
  /** Reads what was put off until a value under `name` is met; whether there was any. */
  meet(name: Name): boolean;
  /**
   * Reads a value of `source` entering a generic at its parameter of the type `target`. What
   * the generic hands to a function it is given is what this call gives it, and is read there.
   */
  enter(source: Type, target: Type, at: Node): void;
  /** Reads that a call at `at` gives a type parameter of the program a type. */
  give(parameter: Type, argument: Type, at: Node): void;
  /** The types that stand for a type parameter: those given where it is asked for. */
  standing(parameter: Type): Iterable<Type>;
  readonly edges: ReadonlyMap<Name, ReadonlySet<Name>>;
  /** The names of the types given to a place that hold a value under a name. */
  within(name: Name): readonly Name[];
}

/** What is put off until one of several names is met. */
interface Reading {
  read: (() => void) | undefined;
}

/** The names a type gives itself, and the types it is spelled from. */
interface Spelled {
  readonly own: readonly Name[];
  readonly from: readonly Type[];
  /** Who made what it is spelled from, where a library did or the checker has not worked it out. */
  readonly maker?: number;
}

/** The maker of what the checker has not worked out. */
const NOBODY = 0;

/**
 * How many types a library makes, or the checker has not worked out, are opened one inside
 * the other, none of them in one of the same making: a mocking library's types lead to ever
 * new ones, each of a part of the last.
 */
const OPENED = 3;

export const NONE: ReadonlySet<Name> = new Set();

const STATIC = "static ";

/** The name a class itself goes by, as a value. */
export const staticSide = (id: string): Name => `${STATIC}${id}`;

export const PARAMETER = "parameter ";

export function naming<Brand>(
  project: ProjectView<Brand>,
  chains: AliasChains,
  classes: ReadonlySet<Name>,
): Naming {
  const { queries } = project;
  const own = project.ownPaths();
  const edges = new Map<Name, Set<Name>>();
  const allNames = new Map<number, ReadonlySet<Name>>();
  const topNames = new Map<number, ReadonlySet<Name>>();
  const pairs = new Map<string, Pair>();
  const ofClass = new Map<Name, Pair[]>();
  const under = new Map<Name, Set<Type>>();
  const regained = new Map<number, Type>();
  const standing = new Map<Name, Map<number, Type>>();
  const spellings = new Map<number, Spelled>();
  const wholes = new Set<Name>();
  const within = new Map<Name, Name[]>();
  const waiting = new Map<Name, Reading[]>();
  const hiding = new Map<number, boolean>();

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
  const stand = (type: Type, parameter: Type): void => {
    const name = parameterName(parameter);
    standing.set(name, (standing.get(name) ?? new Map<number, Type>()).set(type.id, type));
  };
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
          (symbol === undefined ||
            (symbol.flags & (SymbolFlags.TypeLiteral | SymbolFlags.ObjectLiteral)) !== 0) &&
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
      return { own: aliased, from: queries.partsOf(type), maker: NOBODY };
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
    const itself = [
      ...aliased,
      symbol === undefined ? `type ${String(type.id)}` : `symbol ${String(symbol.id)}`,
    ];
    if ((type.objectFlags & ObjectFlags.Mapped) !== 0) {
      const from = [...queries.partsOf(type), ...queries.aliasArgumentsOf(type)];
      return { own: itself, from, maker: symbol?.id ?? NOBODY };
    }
    const properties = queries.propertiesOf(type);
    // The class itself goes by its declaration too, and its values by it alone.
    const side =
      symbol !== undefined && (symbol.flags & SymbolFlags.Class) !== 0
        ? chains.declarationsOf(symbol).map(staticSide)
        : [];
    return {
      own: [...itself, ...side, ...properties.flatMap(converting)],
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
      ...(symbol === undefined || symbol.declarations.some(({ path }) => own.has(path))
        ? {}
        : { maker: symbol.id }),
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
        stand(argument, parameter);
      }
    });
  };
  const read = (start: Type, next: (type: Type) => Spelled): ReadonlySet<Name> => {
    const found = new Set<Name>();
    const seen = new Set([start.id]);
    const pending: { type: Type; inside: readonly number[] }[] = [{ type: start, inside: [] }];
    for (const { type, inside } of pending) {
      const { own: named, from, maker } = next(type);
      named.forEach((name) => found.add(name));
      const within = maker === undefined ? inside : [...inside, maker];
      const again = maker !== undefined && maker !== NOBODY && inside.includes(maker);
      for (const one of again || within.length > OPENED ? [] : from) {
        if (!seen.has(one.id) && seen.size < BUDGET) {
          seen.add(one.id);
          pending.push({ type: one, inside: within });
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
        const { own: named, from, maker } = spelled(one);
        // A type not worked out yet, as `Awaited<T>` or `T[K]`, is what it is made of.
        const inside = !one.isObjectType() || isList(one);
        return { own: named, from: inside ? from : [], ...(maker === undefined ? {} : { maker }) };
      });
      topNames.set(type.id, known);
    }
    return known;
  };

  const handing = (type: Type): ReadonlySet<Name> =>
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
    let known = hiding.get(type.id);
    if (known === undefined) {
      let open = false;
      read(type, (one) => {
        open ||= erases(one);
        return spelled(one);
      });
      known = open;
      hiding.set(type.id, known);
    }
    return known;
  };

  const later = (type: Type, places: readonly (Type | undefined)[], read: () => void): void => {
    if (plain(type) && !isErased(type)) {
      return;
    }
    // What is taken back from a value of no type is asked for by every class.
    if (hides(type)) {
      read();
      return;
    }
    const reading: Reading = { read };
    const met = [type, ...places].flatMap((one) => (one === undefined ? [] : [...names(one)]));
    for (const name of new Set(met)) {
      const known = waiting.get(name) ?? [];
      known.push(reading);
      waiting.set(name, known);
    }
  };
  const meet = (name: Name): boolean => {
    const readings = waiting.get(name);
    waiting.delete(name);
    for (const reading of readings ?? []) {
      const { read } = reading;
      reading.read = undefined;
      read?.();
    }
    return readings !== undefined;
  };

  /** Whether one type is left out of a comparison: it is no object, or the other says all it says. */
  const plain = (type: Type): boolean =>
    (type.flags & (TypeFlags.Primitive | TypeFlags.Never)) !== 0 || isErased(type);
  let entering = false;
  let opened = 0;
  let around: Pair | undefined;
  const relate = (source: Type, target: Type, depth: number, place?: Node): ReadonlySet<Name> => {
    if (isErased(source) && !erases(target)) {
      regained.set(target.id, target);
    }
    if (source.id === target.id || plain(source)) {
      return NONE;
    }
    opened = depth === 0 ? 0 : opened + 1;
    const key = `${String(source.id)}${entering ? "|" : ">"}${String(target.id)}`;
    const known = pairs.get(key);
    const pair = known ?? { source, target, within: new Set(), at: new Map(), lost: NONE };
    if (around !== undefined) {
      pair.within.add(around);
    }
    const file = place?.getSourceFile().fileName;
    if (place !== undefined && file !== undefined && !pair.at.has(file)) {
      pair.at.set(file, place);
    }
    if (known !== undefined) {
      return known.lost;
    }
    pairs.set(key, pair);
    const outer = around;
    around = pair;
    pair.lost = compare(source, target, depth);
    around = outer;
    return pair.lost;
  };
  const joined = (sets: readonly ReadonlySet<Name>[]): ReadonlySet<Name> => {
    const [first = NONE, ...others] = sets.filter((one) => one.size > 0);
    return others.length === 0 ? first : new Set([first, ...others].flatMap((one) => [...one]));
  };
  const lostBeside = (
    parts: readonly (readonly [Type, Type])[],
    depth: number,
  ): ReadonlySet<Name> => joined(parts.map(([from, to]) => relate(from, to, depth + 1)));
  /** Whether a type has each member another cannot be without, by its name. */
  const hasMembers = (source: Type, target: Type): boolean => {
    const has = new Set(queries.propertiesOf(source).map((one) => one.escapedName));
    return queries
      .propertiesOf(target)
      .every((one) => has.has(one.escapedName) || (one.flags & SymbolFlags.Optional) !== 0);
  };
  /** What a value of a type is, and what holds all that is in it, goes on under other names. */
  const lead = (type: Type, to: ReadonlySet<Name>): void => {
    const [is, holds] = [top(type), names(type)];
    edge(is, to);
    if (holds.size > is.size) {
      const itself = `whole ${String(type.id)}`;
      for (const part of wholes.has(itself) ? [] : holds) {
        const known = within.get(part) ?? [];
        known.push(itself);
        within.set(part, known);
      }
      wholes.add(itself);
      edge([itself], to);
    }
  };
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
      const fits =
        same !== undefined || places.length < 2
          ? []
          : queries.assignableEach(places.map((one) => ({ source, target: one })));
      const accepted =
        same === undefined ? places.filter((_one, at) => fits[at] !== false) : [same];
      // The test takes no arm that names a type parameter of its own, so the members decide.
      const alike =
        accepted.length > 0 ? accepted : places.filter((one) => hasMembers(source, one));
      return lostBeside(
        (alike.length === 0 ? places : alike).map((one) => [source, one] as const),
        depth,
      );
    }
    if (target.isIntersectionType()) {
      return lostBeside(
        queries.constituents(target).map((one) => [source, one] as const),
        depth,
      );
    }
    lead(source, top(target));
    for (const name of top(source)) {
      if (around !== undefined && (classes.has(name) || name.startsWith(STATIC))) {
        const met = ofClass.get(name) ?? [];
        met.push(around);
        ofClass.set(name, met);
      }
    }
    if (target.isObjectType() && !isList(target)) {
      for (const name of spelled(target).own) {
        under.set(name, (under.get(name) ?? new Set<Type>()).add(queries.targetOf(target)));
      }
    }
    if (target.isTypeParameter()) {
      stand(source, target);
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
    // A type argument that the value's own type does not have is what it is taken back as.
    for (const one of foreign && given.length === 0 ? taken : []) {
      regained.set(one.id, one);
    }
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
        ...(entering ? [] : from.parameters)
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
    given: ofClass,
    under,
    regained,
    later,
    meet,
    give: (parameter, argument, at) => {
      lead(argument, top(parameter));
      stand(argument, parameter);
      const constraint = queries.baseConstraintOf(parameter);
      // A type parameter keeps the type it stands for, whatever its constraint leaves out.
      if (constraint !== undefined && !constraint.isTypeParameter() && !erases(constraint)) {
        later(argument, [constraint], () => {
          relate(argument, constraint, 0, at);
        });
      }
    },
    standing: (parameter) => {
      const name = parameterName(parameter);
      meet(name);
      return standing.get(name)?.values() ?? [];
    },
    handing,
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
    relate: (source, target, at) => relate(source, target, 0, at),
    enter: (source, target, at) => {
      entering = true;
      relate(source, target, 0, at);
      entering = false;
    },
    edges,
    within: (name) => within.get(name) ?? [],
  };
}
