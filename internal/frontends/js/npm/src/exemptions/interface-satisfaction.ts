/**
 * The interface-satisfaction class: a member is held back when a value of its class comes
 * to stand under an interface, a class it does not extend or an object type that has the
 * member: by an `implements` entry, or by any place the value goes to, alone or within
 * another value, and from there to the next (value-places.ts). A class installed as a
 * global reaches the type the global constructs, assignable or not, because a stub
 * answers only what its caller uses.
 */

import {
  isClassDeclaration,
  isExpressionWithTypeArguments,
  isHeritageClause,
  SyntaxKind,
  type ClassLikeDeclaration,
  type Node,
} from "@typescript/native/ast";
import {
  SignatureKind,
  SymbolFlags,
  TypeFlags,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import { memberComponent, typesAt } from "../class-members.ts";
import { emptyImplementation } from "../findings/implementations.ts";
import { renderPosition } from "../position.ts";
import { installedGlobals } from "./installed-globals.ts";
import type { DetectorInput, Evidence } from "./lifecycle.ts";
import { PARAMETER, staticSide, type Name, type Pair } from "./type-names.ts";
import { closure, flowOf, type Taken } from "./value-places.ts";

/** One class the inventory holds, by its declaration. */
interface ClassAt {
  readonly id: string;
  /** The name node, whose type is the class's instance type, or the declaration without one. */
  readonly name: Node;
  readonly node: ClassLikeDeclaration;
}

/** One side of a class: its instances, or the class itself, by the name its values go by. */
interface Side {
  readonly owner: ClassAt;
  readonly name: Name;
  readonly type: Type | undefined;
}

/** A class member answering an interface member: its declarations, and whether it is empty. */
interface Answering {
  readonly ids: readonly string[];
  readonly method: boolean;
  readonly empty: boolean;
}

/** Whether the value of a member is called. */
type Callable = "yes" | "maybe" | "never";

/** A member a type asks for. */
interface Asked {
  /** The declarations a call through the type names. */
  readonly ids: readonly string[];
  readonly property: TSSymbol;
}

/** What a type asks for, by the name of each member. */
interface Asks {
  readonly all: ReadonlyMap<string, Asked>;
  /** The members a value of the type cannot be without. */
  readonly needed: readonly (readonly [string, Asked])[];
}

/** The types a value under one name comes to stand under. */
interface Further {
  readonly all: ReadonlySet<Type>;
  /** Those it reaches without standing for a type parameter on the way, which stands for many types. */
  readonly plain: ReadonlySet<Type>;
}

/** What holds one member. */
interface Holding {
  /** A record for each type that asks for it and each place, up to {@link MANY}. */
  readonly records: Map<string, Evidence>;
  /** The name it is called by. */
  readonly name: string;
  /** The first place of each file a further type stands at. */
  readonly sites: Map<string, Node>;
  empty: boolean;
}

/**
 * How many records one member has of its own. Classes alike that go through one generic
 * stand under each other's types, so their records would grow with the square of their number.
 * The further types of every member of one name are then read as one.
 */
const MANY = 64;

/** A member whose name an expression makes, which only that expression's readers can spell. */
const COMPUTED = /^\[.*\(/u;

/** What a class extends. */
function extendedBy(node: ClassLikeDeclaration): Node | undefined {
  const [base] =
    node.heritageClauses?.find(
      (one) => isHeritageClause(one) && one.token === SyntaxKind.ExtendsKeyword,
    )?.types ?? [];
  return base !== undefined && isExpressionWithTypeArguments(base) ? base.expression : base;
}

/** How many comparisons are read for the places one of their parts is met in, at most. */
const BUDGET = 4096;

/** The places values of a comparison's source are handed over at, the first of each file. */
function placesOf(pair: Pair): ReadonlyMap<string, Node> {
  const found = new Map<string, Node>();
  const seen = new Set([pair]);
  for (const one of seen) {
    for (const [file, node] of one.at) {
      if (!found.has(file)) {
        found.set(file, node);
      }
    }
    for (const larger of seen.size < BUDGET ? one.within : []) {
      seen.add(larger);
    }
  }
  return found;
}

/**
 * The interface-satisfaction detector: for each type a value of a class comes to stand
 * under, the class's members whose names the type's members carry, each recorded at the
 * place the value leaves its class's own type.
 */
export function interfaceSatisfaction<Brand>(input: DetectorInput<Brand>): readonly Evidence[] {
  const { project, held, targetRoot, sites } = input;
  const { queries } = project;
  const classes = sites.classes.flatMap(({ id, node }): ClassAt[] =>
    node.name === undefined && !isClassDeclaration(node)
      ? []
      : [{ id, name: node.name ?? node, node }],
  );
  if (classes.length === 0) {
    return [];
  }
  const { reach, chains, types, taken, loose, regained, onward, leads } = flowOf(input);
  reach(classes.flatMap(({ id }) => [id, staticSide(id)]));
  const byId = new Map(held.symbols.map((symbol) => [symbol.id, symbol]));
  const clauses = classes.flatMap((owner) =>
    (owner.node.heritageClauses ?? []).flatMap((clause) =>
      isHeritageClause(clause) && clause.token === SyntaxKind.ImplementsKeyword
        ? clause.types.map((entry) => ({ owner, entry }))
        : [],
    ),
  );
  const instances = typesAt(
    project,
    classes.map((owner) => owner.name),
  );
  const sides = classes.flatMap((owner, at): Side[] => {
    const type = instances[at];
    const symbol = type === undefined ? undefined : queries.symbolOfType(type);
    return [
      { owner, name: owner.id, type },
      {
        owner,
        name: staticSide(owner.id),
        type: symbol === undefined ? undefined : queries.typeOfSymbol(symbol),
      },
    ];
  });
  const instanceOf = new Map(sides.map((side) => [side.name, side]));

  const lineage = new Map<number, ReadonlySet<number>>();
  /** The generic targets of one class type and of every class it extends. */
  const lineageOf = (type: Type): ReadonlySet<number> => {
    let known = lineage.get(type.id);
    if (known === undefined) {
      const found = new Set<number>();
      const pending = [type];
      for (const next of pending) {
        const id = next.isObjectType() ? queries.targetOf(next).id : next.id;
        if (!found.has(id)) {
          found.add(id);
          pending.push(...queries.baseTypes(next));
        }
      }
      known = found;
      lineage.set(type.id, known);
    }
    return known;
  };

  const required = new Map<number, Asks>();
  const asksOf = (type: Type): Asks => {
    let known = required.get(type.id);
    if (known === undefined) {
      const all = new Map(
        queries
          .propertiesOf(type)
          .map((property): [string, Asked] => [
            property.escapedName,
            { ids: chains.declarationsOf(property), property },
          ]),
      );
      const needed = [...all].filter(
        ([, { property }]) => (property.flags & SymbolFlags.Optional) === 0,
      );
      known = { all, needed };
      required.set(type.id, known);
    }
    return known;
  };
  const members = new Map<Side, ReadonlyMap<string, Answering>>();
  const answeringOf = (side: Side): ReadonlyMap<string, Answering> => {
    let known = members.get(side);
    if (known === undefined) {
      known = new Map(
        (side.type === undefined ? [] : queries.propertiesOf(side.type)).map((property) => [
          property.escapedName,
          {
            ids: chains.declarationsOf(property),
            method: (property.flags & SymbolFlags.Method) !== 0,
            empty: emptyImplementation(project, property),
          },
        ]),
      );
      members.set(side, known);
    }
    return known;
  };

  const callable = new Map<number, Callable>();
  /** Whether the value of a member is called: its type has a call, leaves it open, or has none. */
  const callOf = (property: TSSymbol): Callable => {
    let known = callable.get(property.id);
    if (known === undefined) {
      const type = queries.typeOfSymbol(property);
      const parts = type === undefined ? [] : queries.constituents(type);
      const calls = (one: Type): boolean =>
        one.isObjectType()
          ? queries.signaturesOf(one, SignatureKind.Call).length > 0 ||
            queries.symbolOfType(one)?.name === "Function"
          : (one.flags & TypeFlags.Primitive) === 0;
      known =
        type === undefined || parts.some(calls)
          ? "yes"
          : parts.some((one) => types.erases(one))
            ? "maybe"
            : "never";
      callable.set(property.id, known);
    }
    return known;
  };
  /** Whether a member of a class is what a type asks for: nobody calls a method where data is asked for. */
  const answers = (member: Answering | undefined, { property }: Asked): member is Answering =>
    member !== undefined && (!member.method || callOf(property) !== "never");
  /** Whether a side of a class has every member a type needs. */
  const fits = (side: Side, type: Type): boolean => {
    const answering = answeringOf(side);
    return asksOf(type).needed.every(([name, asked]) => answers(answering.get(name), asked));
  };

  /** Each member a type may ask for, with the methods that would call it, or too many to name. */
  const doubted = new Map<string, Set<string> | "many">();
  const doubtMember = (member: Answering, { ids }: Asked): void => {
    for (const id of member.ids) {
      const methods = doubted.get(id) ?? new Set<string>();
      if (methods !== "many") {
        ids.forEach((method) => methods.add(method));
      }
      doubted.set(id, methods === "many" || methods.size > MANY ? "many" : methods);
    }
  };
  const holdings = new Map<string, Holding>();
  /** The methods of the further types of every member, by its name. */
  const further = new Map<string, Set<string>>();
  const hold = (side: Side, type: Type, detail: () => string, at: Iterable<Node>): void => {
    const answering = answeringOf(side);
    for (const [name, asked] of asksOf(type).all) {
      const member = answering.get(name);
      if (!answers(member, asked)) {
        continue;
      }
      // A method given as `{}` runs only where the program finds out that it is a function.
      if (member.method && callOf(asked.property) === "maybe") {
        doubtMember(member, asked);
        continue;
      }
      const methods = asked.ids;
      for (const id of member.ids) {
        // A type that is the class's own names the member itself.
        if (methods.includes(id)) {
          continue;
        }
        const { empty } = member;
        const holding = holdings.get(id) ?? {
          records: new Map<string, Evidence>(),
          name,
          sites: new Map<string, Node>(),
          empty,
        };
        holdings.set(id, holding);
        for (const node of at) {
          const { fileName } = node.getSourceFile();
          if (holding.records.size >= MANY) {
            further.set(name, further.get(name) ?? new Set<string>());
            methods.forEach((method) => further.get(name)?.add(method));
            holding.sites.set(fileName, holding.sites.get(fileName) ?? node);
            holding.empty &&= empty;
            continue;
          }
          const key = [side.owner.id, methods.join(), fileName, String(node.pos)].join("\u0000");
          if (!holding.records.has(key)) {
            holding.records.set(key, {
              id,
              detail: detail(),
              site: renderPosition(node.getSourceFile(), targetRoot, node.getStart()),
              implementing: { methods, empty },
              // A class nothing makes a value of hands none over.
              whileLive: side.owner.id,
            });
          }
        }
      }
    }
  };
  /** Whether a type is one a side's class extends, an interface merged into it included. */
  const isExtended = (side: Side, type: Type): boolean =>
    side.type !== undefined &&
    type.isObjectType() &&
    lineageOf(side.type).has(queries.targetOf(type).id);
  /** Holds what a type asks of a class, unless the class extends it and overrides by that. */
  const satisfy = (side: Side, type: Type, at: Iterable<Node>): void => {
    const symbol = queries.symbolOfType(type);
    const flags = symbol?.flags ?? 0;
    const isClass = (flags & SymbolFlags.Class) !== 0 && (flags & SymbolFlags.Interface) === 0;
    if (side.type !== undefined && !(isClass && isExtended(side, type))) {
      const named = (flags & (SymbolFlags.Interface | SymbolFlags.Class)) !== 0;
      const name = (): string => (named ? symbol?.name : undefined) ?? queries.typeToString(type);
      hold(side, type, () => `satisfies ${name()}`, at);
    }
  };

  /** Notes the members a type asks for of a class that lacks others, as a stub taken back as the whole does. */
  const doubt = (side: Side, type: Type): void => {
    const answering = answeringOf(side);
    for (const [name, asked] of asksOf(type).all) {
      const member = answering.get(name);
      if (answers(member, asked)) {
        doubtMember(member, asked);
      }
    }
  };

  typesAt(
    project,
    clauses.map((clause) => clause.entry),
  ).forEach((type, at) => {
    const clause = clauses[at];
    for (const part of type === undefined || clause === undefined
      ? []
      : queries.constituents(type)) {
      const side = clause === undefined ? undefined : instanceOf.get(clause.owner.id);
      if (clause !== undefined && side !== undefined) {
        satisfy(side, part, [clause.entry]);
      }
    }
  });

  let reached = new Map<Name, Further>();
  /** The types of the places a value under a name goes to, and on from there. */
  const typesFrom = (name: Name): Further => {
    let known = reached.get(name);
    if (known === undefined) {
      const typesOf = (names: Iterable<Name>): ReadonlySet<Type> =>
        new Set([...names].flatMap((one) => [...(types.under.get(one) ?? [])]));
      const next = (one: Name): Iterable<Name> => types.edges.get(one) ?? [];
      known = {
        all: typesOf(closure([name], next)),
        plain: typesOf(closure([name], (one) => (one.startsWith(PARAMETER) ? [] : next(one)))),
      };
      reached.set(name, known);
    }
    return known;
  };
  for (const side of sides) {
    const { owner } = side;
    const met = new Map<Type, Map<string, Node>>();
    // Classes alike reach each other's types, so what one reaches is let go before the next.
    reached = new Map<Name, Further>();
    for (const pair of types.given.get(side.name) ?? []) {
      const places = placesOf(pair);
      // Where a class stands for its base by extending it alone, its members override.
      const extending = [...places.values()].every((node) => node === owner.name);
      // A value that is what its place asks for goes on only to what it is too: a type
      // parameter stands for many types, and an interface is narrowed to each of its kinds.
      // A stub given by an assertion, or as a part of a type, goes wherever its place leads.
      const target = queries.targetOf(pair.target);
      const honest =
        !target.isObjectType() || (asksOf(target).needed.length > 0 && fits(side, target));
      for (const name of types.top(pair.target)) {
        const { all, plain } = typesFrom(name);
        for (const type of all) {
          if (extending && isExtended(side, type)) {
            continue;
          }
          if (honest && !fits(side, type)) {
            if (plain.has(type)) {
              doubt(side, type);
            }
            continue;
          }
          const known = met.get(type) ?? new Map<string, Node>();
          for (const [file, node] of places) {
            known.set(file, known.get(file) ?? node);
          }
          met.set(type, known);
        }
      }
    }
    for (const [type, at] of met) {
      satisfy(side, type, [...at.values()]);
    }
  }

  for (const one of installedGlobals(project, held, chains, sites)) {
    const side = instanceOf.get(one.id);
    for (const instance of side === undefined ? [] : one.instances) {
      if (side !== undefined) {
        hold(side, instance, () => `installed as the global ${one.global}`, [one.site]);
      }
    }
  }
  /** The name a member is called by. */
  const nameOf = (id: string): string => {
    const symbol = byId.get(id);
    return (symbol === undefined ? "" : (memberComponent(symbol, byId) ?? "")).replace(
      /:static$/u,
      "",
    );
  };
  const calls = new Map<Name, Taken[]>();
  const picked = new Set<Name>();
  for (const one of taken) {
    for (const name of one.names) {
      if (one.how === "named") {
        picked.add(name);
      } else if (one.how.startsWith("call ")) {
        calls.set(name, [...(calls.get(name) ?? []), one]);
      }
    }
  }
  const bases = typesAt(
    project,
    classes.flatMap(({ node }) => extendedBy(node) ?? []),
  );
  let next = 0;
  const unknownBase = new Set(
    classes.flatMap(({ id, node }) => {
      const base = extendedBy(node) === undefined ? undefined : bases[next++];
      return base !== undefined && types.erases(base) ? [id] : [];
    }),
  );
  const kept = new Set<Name>();
  /** Whether a value under a name, or one that holds it, goes where anybody may call it by name. */
  const isLoose = (name: Name): boolean => {
    const seen = new Set([name]);
    for (const one of seen) {
      if (loose.has(one)) {
        return true;
      }
      for (const next of [...onward(one), ...leads(one)]) {
        if (!kept.has(next)) {
          seen.add(next);
        }
      }
    }
    seen.forEach((one) => kept.add(one));
    return false;
  };
  let returned: Map<string, Type[]> | undefined;
  /** The types a lost value is given back under, by the names of their members. */
  const returnedBy = (): ReadonlyMap<string, readonly Type[]> => {
    if (returned === undefined) {
      returned = new Map();
      for (const type of regained()) {
        for (const name of asksOf(type).all.keys()) {
          const asking = returned.get(name) ?? [];
          asking.push(type);
          returned.set(name, asking);
        }
      }
    }
    return returned;
  };
  const byName = sides.flatMap((side): Evidence[] => {
    const { owner, name } = side;
    const members = [...answeringOf(side).values()].flatMap(({ ids }) => ids);
    const site = renderPosition(owner.name.getSourceFile(), targetRoot, owner.name.getStart());
    const is = [...closure([name], onward)];
    const called = is.flatMap((one) => calls.get(one) ?? []);
    // Whoever has a value whose type is lost calls its methods by name alone, and has it
    // back under each type it fits. What the class itself is given to makes its values.
    const lost = isLoose(name) || isLoose(staticSide(owner.id));
    if (lost && side.type !== undefined) {
      const back = new Set(
        [...answeringOf(side).keys()].flatMap((member) => returnedBy().get(member) ?? []),
      );
      for (const type of back) {
        if (isExtended(side, type)) {
          continue;
        }
        if (fits(side, type)) {
          satisfy(side, type, [owner.name]);
        } else {
          doubt(side, type);
        }
      }
    }
    const byNobody = { detail: "called by a name no type tells", site, erased: true } as const;
    const any = unknownBase.has(owner.id) || is.some((one) => picked.has(one));
    return members.flatMap((id): Evidence[] => {
      const member = nameOf(id);
      const doubt = doubted.get(id);
      const uses = called.filter(({ how }) => how === `call ${member}`);
      return [
        ...uses.map(({ at, detail, within }) => ({
          id,
          detail,
          site: renderPosition(at.getSourceFile(), targetRoot, at.getStart()),
          whileLive: within,
        })),
        ...(any || doubted.get(id) === "many" || (lost && input.spoken.has(member))
          ? [{ ...byNobody, id }]
          : []),
        ...(doubt instanceof Set
          ? [{ ...byNobody, id, implementing: { methods: [...doubt], empty: false } }]
          : []),
      ];
    });
  });
  // The members of an interface a name picks, and those whose own name an expression makes.
  const unnamed = held.symbols.flatMap((symbol): Evidence[] =>
    (picked.has(symbol.parent) && byId.get(symbol.parent)?.kind === "interface") ||
    COMPUTED.test(memberComponent(symbol, byId) ?? "")
      ? [
          {
            id: symbol.id,
            detail: "called by a name no type tells",
            site: symbol.position,
            erased: true as const,
          },
        ]
      : [],
  );
  const named = new Map([...further].map(([name, methods]) => [name, [...methods]] as const));
  const satisfying = [...holdings].flatMap(([id, { records, name, sites: at, empty }]) => {
    const places = [...at.values()].map((node) =>
      renderPosition(node.getSourceFile(), targetRoot, node.getStart()),
    );
    const [site] = places;
    return [
      ...records.values(),
      ...(site === undefined
        ? []
        : [
            {
              id,
              detail: "satisfies further types",
              site,
              sites: places,
              implementing: { methods: named.get(name) ?? [], empty },
            },
          ]),
    ];
  });
  return [...satisfying, ...byName, ...unnamed];
}
