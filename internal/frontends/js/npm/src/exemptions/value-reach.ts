/**
 * What a value of one type carries: the classes of the target it holds, and the data
 * members of the other object types the target writes that it holds. A second walk, over
 * every type the type names, answers the type parameters it is written from.
 */

import {
  ObjectFlags,
  SignatureKind,
  SymbolFlags,
  TypeFlags,
  type ObjectType,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import { classNames, typesAt } from "../class-members.ts";
import type { Inventory } from "../inventory.ts";
import type { ProjectView } from "../session.ts";

/**
 * The object types whose members the walk reads whatever declares them. A reverse-mapped
 * type has no symbol: it is the shape the checker infers from an argument the target
 * writes against a homomorphic mapped type; a destructuring rest's type is the shape the
 * checker copies from the properties no sibling takes.
 */
const WRITTEN =
  ObjectFlags.ObjectLiteral |
  ObjectFlags.Mapped |
  ObjectFlags.ReverseMapped |
  ObjectFlags.ObjectRestType;

/** The symbols of an anonymous object type the target writes as a type. */
const LITERAL_SYMBOLS = SymbolFlags.TypeLiteral | SymbolFlags.ObjectLiteral;

/**
 * How many instantiations of one generic type one walk reads at most. A generic type that
 * instantiates itself afresh at each level has no end.
 */
const INSTANTIATIONS = 32;

/**
 * How many types one walk reads at most. The checker instantiates some types afresh at each
 * step without a reference to count, such as a recursive conditional type's parts or a
 * generic signature's parameters, so only a bound ends the walk.
 */
const WALK_BUDGET = 4096;

/** What a value of one type carries that the target declares. */
export interface Reached {
  /** The identifiers of the target's classes the value holds. */
  readonly classes: ReadonlySet<string>;
  /** The data members of the interfaces and object types the target writes, other than its classes. */
  readonly members: readonly TSSymbol[];
}

/** The type parameters one type is written from. */
interface WrittenOver {
  /** Each type parameter met, a class's `this` type aside. */
  readonly parameters: readonly Type[];
  /** Whether the walk ended before its bounds. */
  readonly complete: boolean;
}

/** What each type's values carry, each type's parts asked of the checker once. */
export interface ValueReach {
  /** What a value of one type carries. */
  reachedFrom(type: Type): Reached;
  /** The type parameters one type names, its type arguments and call signatures included. */
  writtenOver(type: Type): WrittenOver;
}

/** The method a serializer calls on a value that carries one, whose answer it writes instead. */
const SERIALIZED_CONVERSION = "toJSON";

/** The types that keep nothing of a value they are given, or that a decode gives a value. */
export const ERASED = TypeFlags.Any | TypeFlags.Unknown;

/** The global array types, whose element type is what an array value carries. */
function arrayTargets<Brand>(project: ProjectView<Brand>): ReadonlySet<number> {
  const queries = project.queries;
  return new Set(
    ["Array", "ReadonlyArray"].flatMap((name) => {
      const symbol = queries.resolveName(name, SymbolFlags.Type, undefined, false);
      return symbol === undefined ? [] : [queries.declaredTypeOf(symbol).id];
    }),
  );
}

/**
 * How one walk reads a type: `members` the types its value holds, collecting classes and
 * members; `over` every type it names, ending at a `this` type, collecting type parameters.
 */
type Mode = "members" | "over";

/**
 * What two types written alike share, but for what is not resolved yet in them: a type
 * parameter, or a type computed from one. Every other type has a shape of its own, a string
 * literal and a primitive among them. `open` where something in it is not resolved.
 */
interface Shape {
  readonly id: string;
  readonly open: boolean;
}

/**
 * One instantiation of a generic: its name for the walk, what it is given, and what of that a
 * walk still reads where it has read the generic at another instance of the same shape.
 */
interface Instance {
  readonly generic: string;
  readonly given: readonly Type[];
  readonly rest: readonly Type[];
}

/** How deep a shape is read: a mapped type can hold a new one at each step. */
const SHAPE_DEPTH = 8;

/** The walks over one project's types, against the classes of `held`, the same project's inventory. */
export function valueReach<Brand>(project: ProjectView<Brand>, held: Inventory): ValueReach {
  const queries = project.queries;
  const names = [...classNames(project, held)];
  const declared = typesAt(
    project,
    names.map(([, node]) => node),
  );
  const classOfTarget = new Map<number, string>();
  names.forEach(([id], index) => {
    const type = declared[index];
    if (type !== undefined) {
      classOfTarget.set(type.id, id);
    }
  });
  const arrays = arrayTargets(project);
  const own = project.ownPaths();
  const children = new Map<number, readonly Type[]>();
  const named = new Map<number, { readonly types: readonly Type[]; readonly own: number[] }>();
  const written = new Map<number, boolean>();
  const holds = new Map<number, readonly Type[]>();
  const targets = new Map<number, Type>();
  const generic = new Map<number, ReadonlyMap<string, number | undefined>>();
  const shapes = new Map<number, Shape>();
  const reached = new Map<number, Reached>();

  /** The generic target of a type reference, and the type itself otherwise. */
  const targetOf = (type: ObjectType): Type => {
    if ((type.objectFlags & ObjectFlags.Reference) === 0) {
      return type;
    }
    let known = targets.get(type.id);
    if (known === undefined) {
      known = queries.targetOf(type);
      targets.set(type.id, known);
    }
    return known;
  };

  const classOf = (type: Type): string | undefined => {
    if (!type.isObjectType()) {
      return undefined;
    }
    return classOfTarget.get(type.id) ?? classOfTarget.get(targetOf(type).id);
  };

  /** Whether the target writes the object type, so its members are what the value holds. */
  const isWritten = (type: ObjectType): boolean => {
    let known = written.get(type.id);
    if (known === undefined) {
      known = writes(type);
      written.set(type.id, known);
    }
    return known;
  };
  const writes = (type: ObjectType): boolean => {
    if ((type.objectFlags & WRITTEN) !== 0) {
      return true;
    }
    const symbol: TSSymbol | undefined = queries.symbolOfType(type);
    if (symbol === undefined) {
      return false;
    }
    if ((type.objectFlags & ObjectFlags.Anonymous) !== 0) {
      return (symbol.flags & LITERAL_SYMBOLS) !== 0;
    }
    // A class the inventory holds is read as a class before this, so an own class
    // here is one it does not hold, such as a class declared in a function.
    return (
      (symbol.flags & (SymbolFlags.Interface | SymbolFlags.Class)) !== 0 &&
      symbol.declarations.every((handle) => own.has(handle.path))
    );
  };

  const dataMembers = (type: Type): readonly TSSymbol[] =>
    queries.propertiesOf(type).filter((property) => (property.flags & SymbolFlags.Property) !== 0);

  /**
   * The types a value of one object type holds, read once per type: its data members', the
   * getters' of a type other than a class of the target (a class's sit on its prototype, which
   * a serializer does not read: https://tc39.es/ecma262/#sec-enumerableownproperties), its
   * index signatures', and each result of its `toJSON`, which a serializer emits in its place
   * (https://tc39.es/ecma262/#sec-serializejsonproperty, step 2).
   */
  const memberTypes = (type: Type): readonly Type[] => {
    const known = holds.get(type.id);
    if (known !== undefined) {
      return known;
    }
    const getters = classOf(type) === undefined ? SymbolFlags.GetAccessor : 0;
    const properties = queries.propertiesOf(type);
    const members = properties.filter(
      (property) => (property.flags & (SymbolFlags.Property | getters)) !== 0,
    );
    const conversions = properties.filter((property) => property.name === SERIALIZED_CONVERSION);
    const results = queries.typesOfSymbols(conversions).flatMap((conversion) => {
      if (conversion === undefined) {
        return [];
      }
      return queries
        .signaturesOf(conversion, SignatureKind.Call)
        .flatMap((signature) => queries.returnTypeOf(signature) ?? []);
    });
    const found = [
      ...queries.typesOfSymbols(members).filter((held): held is Type => held !== undefined),
      ...queries.indexInfosOf(type).map((info) => info.valueType),
      ...results,
    ];
    holds.set(type.id, found);
    return found;
  };

  const isList = (type: ObjectType): boolean => {
    const target = targetOf(type);
    return (
      type.isTypeReference() &&
      (arrays.has(target.id) ||
        (target.isObjectType() && (target.objectFlags & ObjectFlags.Tuple) !== 0))
    );
  };

  /** Whether the walk reads one type's members because the target writes the type, not as a class. */
  const writtenObject = (type: Type): boolean =>
    type.isObjectType() && classOf(type) === undefined && !isList(type) && isWritten(type);

  /** Whether one type is generic, so the walk also reads the types it is written from. */
  const opens = (type: Type): boolean =>
    (type.flags & TypeFlags.InstantiableNonPrimitive) !== 0 ||
    type.isIntersectionType() ||
    (type.isObjectType() &&
      (type.objectFlags & (ObjectFlags.Mapped | ObjectFlags.ReverseMapped)) !== 0);

  /**
   * The types an instance of another program's generic type holds of its type arguments:
   * its index signatures', and those of the data members whose type the instantiation
   * changes, which its generic declaration writes over a type parameter of its own. The
   * checker gives a member written over none the declaration's own type, as it does a
   * member a project's declaration merges in, which a value of the type need not have.
   */
  const argumentMembers = (type: ObjectType): readonly Type[] => {
    const target = targetOf(type);
    let declaredTypes = generic.get(target.id);
    if (declaredTypes === undefined) {
      const properties = dataMembers(target);
      const types = queries.typesOfSymbols(properties);
      declaredTypes = new Map(
        properties.map((property, at) => [property.escapedName, types[at]?.id]),
      );
      generic.set(target.id, declaredTypes);
    }
    const known = declaredTypes;
    const properties = dataMembers(type).filter((property) => known.has(property.escapedName));
    const types = queries.typesOfSymbols(properties);
    return [
      ...types.filter(
        (one, at): one is Type =>
          one !== undefined && one.id !== known.get(properties[at]?.escapedName ?? ""),
      ),
      ...queries.indexInfosOf(type).map((info) => info.valueType),
    ];
  };

  const interned = new Map<string, Shape>();
  const intern = (text: string, open: boolean): Shape => {
    const known = interned.get(text);
    if (known !== undefined) {
      return known;
    }
    const made = { id: String(interned.size), open };
    interned.set(text, made);
    return made;
  };
  const composed = (form: string, parts: readonly Shape[]): Shape =>
    intern(
      `${form} ${parts.map((part) => part.id).join(" ")}`,
      parts.some((part) => part.open),
    );

  /** The shape of one type, itself where it is met again below itself or too deep. */
  const shapeOf = (type: Type, depth: number): Shape => {
    const known = shapes.get(type.id);
    if (known !== undefined) {
      return known;
    }
    const itself = intern(`type ${String(type.id)}`, false);
    if (depth > SHAPE_DEPTH) {
      return itself;
    }
    shapes.set(type.id, itself);
    const shape = shapeRead(type, depth);
    shapes.set(type.id, shape);
    return shape;
  };
  const shapeRead = (type: Type, depth: number): Shape => {
    if ((type.flags & TypeFlags.Instantiable) !== 0) {
      // A pattern such as `json:${string}` holds no type parameter, so it is resolved.
      const pattern = (type.flags & (TypeFlags.TemplateLiteral | TypeFlags.StringMapping)) !== 0;
      const resolved =
        pattern && !queries.partsOf(type).some((part) => shapeOf(part, depth + 1).open);
      return resolved ? intern(`type ${String(type.id)}`, false) : intern("unresolved", true);
    }
    if (type.isUnionType() || type.isIntersectionType()) {
      const parts = queries.constituents(type).map((part) => shapeOf(part, depth + 1));
      return composed(type.isUnionType() ? "union" : "intersection", parts);
    }
    const instance = instanceOf(type);
    return instance === undefined
      ? intern(`type ${String(type.id)}`, false)
      : instanceShape(instance, depth);
  };
  const instanceShape = (instance: Instance, depth: number): Shape =>
    composed(
      instance.generic,
      instance.given.map((one) => shapeOf(one, depth + 1)),
    );

  /** The constituents of one type that are type parameters, or an indexed access into one. */
  const parametersOf = (type: Type): readonly Type[] =>
    (type.isUnionType() || type.isIntersectionType() ? queries.constituents(type) : [type]).filter(
      (part) => (part.flags & TypeFlags.TypeVariable) !== 0,
    );

  /**
   * The generic one type instantiates, with the arguments: a type alias by its symbol, a mapped
   * type by its own symbol, given by the types it is spelled from, since a union keeps no alias
   * of what it joins, else a class or an interface by its generic type.
   */
  const instanceOf = (type: Type): Instance | undefined => {
    const aliased = queries.aliasArgumentsOf(type);
    if (aliased.length > 0) {
      const alias = queries.aliasSymbolOf(type);
      return alias === undefined
        ? undefined
        : { generic: `alias ${String(alias.id)}`, given: aliased, rest: aliased };
    }
    if (type.isMappedType()) {
      const symbol = queries.symbolOfType(type);
      const given = queries.partsOf(type);
      return symbol === undefined
        ? undefined
        : {
            generic: `mapped ${String(symbol.id)}`,
            given,
            // A template that names the mapped type again makes a new one at each step, by way of
            // a conditional type, so of the values only the type parameters are read again.
            rest: given.flatMap((part, at) => (at === 0 ? [part] : parametersOf(part))),
          };
    }
    const target = type.isObjectType() ? targetOf(type) : type;
    const given = target.id === type.id ? [] : queries.typeArguments(type);
    return given.length > 0
      ? { generic: `type ${String(target.id)}`, given, rest: given }
      : undefined;
  };

  /**
   * The types a value of one type holds, read once per type, and at a generic type its
   * parts and alias arguments.
   */
  const childrenOf = (type: Type): readonly Type[] => {
    const known = children.get(type.id);
    if (known !== undefined) {
      return known;
    }
    const found: Type[] = [];
    if (type.isUnionType() || type.isIntersectionType()) {
      found.push(...queries.constituents(type));
    } else if (type.isTypeParameter() && type.isThisType === true) {
      // A value of a class's polymorphic `this` type is an instance of the class.
      const constraint = queries.constraintOf(type);
      found.push(...(constraint === undefined ? [] : [constraint]));
    } else if (type.isObjectType()) {
      if (classOf(type) !== undefined || (!isList(type) && isWritten(type))) {
        found.push(...memberTypes(type));
      } else if (isList(type)) {
        found.push(...queries.typeArguments(type));
      } else if (type.isTypeReference()) {
        found.push(...argumentMembers(type));
      }
    }
    if (opens(type) && !(type.isTypeParameter() && type.isThisType === true)) {
      found.push(...queries.partsOf(type), ...queries.aliasArgumentsOf(type));
    }
    children.set(type.id, found);
    return found;
  };

  /**
   * The types an object type names besides what its value holds, read once per type: its
   * type arguments, the parameters and results of its call signatures, and, of an object
   * type the target writes, the types of the methods it declares itself; with the type
   * parameters those signatures declare, which name nothing of the value. A constructor's
   * instances are not its value, so its construct signatures name nothing.
   */
  const namedBy = (
    type: ObjectType,
  ): { readonly types: readonly Type[]; readonly own: number[] } => {
    let known = named.get(type.id);
    if (known === undefined) {
      const signatures = queries.signaturesOf(type, SignatureKind.Call);
      const methods = writtenObject(type)
        ? queries
            .propertiesOf(type)
            .filter(
              (property) =>
                (property.flags & SymbolFlags.Method) !== 0 &&
                property.declarations.every((handle) => own.has(handle.path)),
            )
        : [];
      known = {
        types: [
          ...queries.typeArguments(type),
          ...signatures.flatMap((signature) => [
            ...signature.parameters.map((_parameter, at) => queries.typeAtPosition(signature, at)),
            ...[queries.returnTypeOf(signature)].filter((one) => one !== undefined),
          ]),
          ...queries.typesOfSymbols(methods).filter((one): one is Type => one !== undefined),
        ],
        own: signatures.flatMap((signature) => [...(signature.typeParameters ?? [])]),
      };
      named.set(type.id, known);
    }
    return known;
  };

  /** One walk from `start`, read as `mode` says. */
  const walk = (start: Type, mode: Mode) => {
    const classes = new Set<string>();
    const found: TSSymbol[] = [];
    const parameters = new Map<number, Type>();
    const declaredHere = new Set<number>();
    const instances = new Map<number, number>();
    const opened = new Set<string>();
    let complete = true;
    const seen = new Set<number>();
    const pending = [start];
    // The loop reads each type pushed while it runs, breadth first.
    for (const next of pending) {
      if (seen.has(next.id)) {
        continue;
      }
      if (seen.size >= WALK_BUDGET) {
        complete = false;
        break;
      }
      seen.add(next.id);
      if (next.isTypeParameter() && declaredHere.has(next.id)) {
        continue;
      }
      // What a generic is written from is read once for each shape of its arguments; another
      // instance of the shape says no more than its arguments, and a recursive generic makes
      // one afresh at each step.
      const instance = next.isObjectType() && isList(next) ? undefined : instanceOf(next);
      const shape = instance === undefined ? undefined : instanceShape(instance, 0);
      if (instance !== undefined && shape?.open === true) {
        if (opened.has(shape.id)) {
          pending.push(...instance.rest);
          continue;
        }
        opened.add(shape.id);
      }
      if (next.isObjectType() && (next.objectFlags & ObjectFlags.Reference) !== 0) {
        const target = targetOf(next).id;
        const count = (instances.get(target) ?? 0) + 1;
        instances.set(target, count);
        if (count > INSTANTIATIONS) {
          complete = false;
          continue;
        }
      }
      const owner = classOf(next);
      if (mode === "members" && owner !== undefined) {
        classes.add(owner);
      } else if (mode === "members" && writtenObject(next)) {
        found.push(...dataMembers(next));
      }
      if (next.isTypeParameter() && next.isThisType !== true) {
        parameters.set(next.id, next);
      }
      // A result typed `this` is the receiver, whose own type arguments say nothing of
      // what the call hands back, so what a type is written over ends there.
      if (mode === "over" && next.isTypeParameter() && next.isThisType === true) {
        continue;
      }
      pending.push(...childrenOf(next));
      if (mode === "over" && next.isObjectType()) {
        const { types, own: local } = namedBy(next);
        for (const id of local) {
          declaredHere.add(id);
        }
        pending.push(...types);
      }
    }
    return { classes, found, parameters, complete };
  };

  return {
    reachedFrom: (type) => {
      let known = reached.get(type.id);
      if (known === undefined) {
        const { classes, found } = walk(type, "members");
        known = { classes, members: found };
        reached.set(type.id, known);
      }
      return known;
    },
    writtenOver: (type) => {
      const { parameters, complete } = walk(type, "over");
      return { parameters: [...parameters.values()], complete };
    },
  };
}
