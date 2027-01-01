/**
 * The uses of a conversion method that no line names: `toJSON`, `toString` and their kin,
 * which the language or a serializer calls on a value. No value is followed. Every place a
 * value that can have one goes to is read once, with the type the value has and the type the place expects,
 * each as the names it is spelled by. A conversion uses the methods of what the value's
 * names stand for. Where a name gives way to another, values under the second can be the
 * first's, and where it gives way to `any`, `unknown`, `object` or `{}`, nobody can say who
 * converts them.
 */

import { memberComponent } from "../class-members.ts";
import type { InventorySymbol } from "../inventory.ts";
import { renderPosition } from "../position.ts";
import type { DetectorInput, Evidence } from "./lifecycle.ts";
import { SERIALIZED, LOCAL, isConversion, type Name, NONE, staticSide } from "./type-names.ts";
import { type How, type Taken, closure, flowOf } from "./value-places.ts";

/** What the uses of the conversion methods of one project come to. */
interface Converted {
  /** Each use, recorded at the first place of each declaration that makes it. */
  readonly used: readonly Evidence[];
  /** Each method a value of which loses its type where nobody can say who converts it. */
  readonly erased: ReadonlySet<string>;
}

/** How many places may use one method before others used by the same places are recorded by it. */
const MANY = 64;

/** The uses of the conversion methods of one project's declarations. */
function convertedIn<Brand>(input: DetectorInput<Brand>): Converted {
  const { held, targetRoot } = input;
  const byId = new Map(held.symbols.map((symbol) => [symbol.id, symbol]));
  /** The name a conversion calls a member by, on an instance or on the class itself. */
  const called = (symbol: InventorySymbol): string =>
    (memberComponent(symbol, byId) ?? "").replace(/:static$/u, "");
  const methods = held.symbols.filter((symbol) => isConversion(called(symbol)));
  if (methods.length === 0) {
    return { used: [], erased: NONE };
  }
  const { reach, taken, bases, derived, lost, onward, leads } = flowOf(input);
  reach(methods.flatMap(({ id, parent }) => [id, parent, staticSide(parent)]));
  const byName = new Map<Name, Taken[]>();
  for (const one of taken) {
    for (const name of one.how === "erased" ? [] : one.names) {
      const known = byName.get(name) ?? [];
      known.push(one);
      byName.set(name, known);
    }
  }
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
