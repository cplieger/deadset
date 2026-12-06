import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { nodeHost } from "../../bin/node-host.ts";
import { contractDocument, fixture } from "../../__test-helpers__/fixtures.ts";
import { runSweep, type RunSweep } from "../analysis.ts";
import { componentsOf, listing, type Component } from "./components.ts";
import { graphOf } from "./graph.ts";
import type { InventorySymbol } from "../inventory.ts";
import { matrixOf } from "./matrix.ts";
import { sweep } from "./sweep.ts";
import { policyOf } from "../../__test-helpers__/sweep.ts";
import type { Reference } from "../references.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";
import { openFiltered, resolveIsolated } from "../../__test-helpers__/isolated.ts";

/**
 * The fixture holding one instance of each component shape, swept once in the mode a
 * report is built in, for every case below.
 */
const COMPONENTS = ((): RunSweep => {
  const target = fixture("projects", "components");
  const document = join(target, "deadset.json");
  const { config } = resolveIsolated({
    repository: { text: readFileSync(document, "utf8"), label: document },
  });
  const host = nodeHost();
  return runSweep(openEngine({ collectTiming: false }), host, scopeForDir(host, target), config, {
    marked: [],
    mode: { production: true },
  });
})();

/** The fixture's declarations by identifier, each spelled by its file and display name. */
const NAMES = new Map(
  COMPONENTS.matrix.union.symbols.map((symbol) => [
    symbol.id,
    `${symbol.position.path}#${symbol.name}`,
  ]),
);

function named(ids: readonly string[]): string[] {
  return ids.map((id) => NAMES.get(id) ?? id);
}

/** The component whose members include the declaration one name spells. */
function componentOf(name: string): Component | undefined {
  return COMPONENTS.sweep.components.find((component) => named(component.members).includes(name));
}

/** The golden table: one line per component, so a diff names the component that moved. */
function goldenText(swept: RunSweep): string {
  const refs = new Map(swept.matrix.union.symbols.map((symbol) => [symbol.id, symbol.ref]));
  const spelled = (ids: readonly string[]): string =>
    ids.length === 0 ? "-" : ids.map((id) => refs.get(id) ?? id).join(" ");
  return swept.sweep.components
    .map(
      (component) =>
        `${component.id}\tlines=${String(component.deletableLines)}\n` +
        `\troots\t${spelled(component.roots)}\n` +
        `\tmembers\t${spelled(component.members)}\n`,
    )
    .join("");
}

describe("the dead components of one project", () => {
  it("is the committed golden table, component for component", async () => {
    await expect(
      goldenText(COMPONENTS),
      "the table is produced by the production path; to record a reviewed change run " +
        "`npx vitest --run -u src/components.test.ts` and read the diff as production code",
    ).toMatchFileSnapshot(fixture("golden", "components.components.txt"));
  });

  it("places a dead class's members in the class's component, rooted at the class", () => {
    const held = componentOf("src/types.ts#Unused");

    expect(named(held?.members ?? [])).toEqual([
      "src/types.ts#Unused",
      "src/types.ts#Unused.count",
      "src/types.ts#Unused.bump",
    ]);
    expect(named(held?.roots ?? []), "a member of a dead container is never a root").toEqual([
      "src/types.ts#Unused",
    ]);
    expect(held?.deletableLines, "the class's own lines, its members written inside them").toBe(8);
  });

  it("places a dead interface's members in the interface's component", () => {
    expect(named(componentOf("src/types.ts#Shape")?.members ?? [])).toEqual([
      "src/types.ts#Shape",
      "src/types.ts#Shape.name",
      "src/types.ts#Shape.area",
    ]);
  });

  it("groups a ring of dead functions into one component with every member a root", () => {
    const held = componentOf("src/cycle.ts#first");

    expect(named(held?.members ?? [])).toEqual([
      "src/cycle.ts#first",
      "src/cycle.ts#second",
      "src/cycle.ts#third",
    ]);
    expect(named(held?.roots ?? []), "no dead declaration outside the ring references one").toEqual(
      named(held?.members ?? []),
    );
  });

  it("roots a test of dead code together with the declarations it exercises, and leaves every other test-file declaration out", () => {
    const held = componentOf("src/catalog.test.ts#testDeadOnly");

    expect(named(held?.roots ?? [])).toEqual([
      "src/catalog.test.ts#testDeadOnly",
      "src/catalog.ts#deadOne",
      "src/catalog.ts#deadTwo",
    ]);
    expect(named(held?.members ?? [])).toEqual([
      "src/catalog.test.ts#testDeadOnly",
      "src/catalog.ts#deadOne",
      "src/catalog.ts#deadTwo",
    ]);
    expect(componentOf("src/catalog.test.ts#testMixed")).toBeUndefined();
    expect(componentOf("src/catalog.test.ts#assertSum")).toBeUndefined();
  });

  it("puts a test of dead code in the component of the declarations it exercises", () => {
    const admitted = COMPONENTS.sweep.candidates
      .filter((candidate) => candidate.testOfDeadCode)
      .map((candidate) => NAMES.get(candidate.id));

    expect(admitted, "the test referencing only dead declarations, and not the other").toEqual([
      "src/catalog.test.ts#testDeadOnly",
    ]);
    expect(componentOf("src/catalog.test.ts#testDeadOnly")).toBe(
      componentOf("src/catalog.ts#deadTwo"),
    );
  });

  it("places what falls with a root in the root's component", () => {
    const held = componentOf("src/shared.ts#onlyLeft");

    expect(named(held?.roots ?? [])).toContain("src/shared.ts#left");
    expect(
      named(held?.roots ?? []),
      "a declaration that falls with a root is never one",
    ).not.toContain("src/shared.ts#onlyLeft");
  });

  it("joins two roots and what both reach into one component, rooted at both", () => {
    const held = componentOf("src/shared.ts#sharedHelper");

    expect(named(held?.members ?? [])).toEqual([
      "src/shared.ts#left",
      "src/shared.ts#right",
      "src/shared.ts#sharedHelper",
      "src/shared.ts#onlyLeft",
    ]);
    expect(named(held?.roots ?? [])).toEqual(["src/shared.ts#left", "src/shared.ts#right"]);
  });

  it("gives every component a root and every dead declaration outside the test files, and every test of dead code, one component", () => {
    const members = COMPONENTS.sweep.components.flatMap((component) => component.members);

    expect(COMPONENTS.sweep.components.filter((component) => component.roots.length === 0)).toEqual(
      [],
    );
    expect(new Set(members).size).toBe(members.length);
    const union = COMPONENTS.matrix.union;
    const inTestFile = new Set(
      union.symbols.filter((_symbol, at) => union.test[at] === true).map((symbol) => symbol.id),
    );
    expect(members.length).toBe(
      COMPONENTS.sweep.candidates.filter(
        (candidate) => !inTestFile.has(candidate.id) || candidate.testOfDeadCode,
      ).length,
    );
  });

  it("mints identifiers of the form the finding schema declares, prefixed with this analyzer", () => {
    const schema = contractDocument("finding.schema.json") as {
      properties: { component: { properties: { id: { pattern: string } } } };
    };
    const pattern = new RegExp(schema.properties.component.properties.id.pattern, "u");
    const ids = COMPONENTS.sweep.components.map((component) => component.id);

    expect(ids.filter((id) => !pattern.test(id) || !id.startsWith("deadset-ts/"))).toEqual([]);
    expect(new Set(ids).size, "one identifier per component").toBe(ids.length);
  });
});

describe("the cascade modes", () => {
  const held = componentOf("src/types.ts#Unused");

  it("are the modes the configuration schema declares", () => {
    const schema = contractDocument("config.schema.json") as {
      properties: { reporters: { properties: { cascade: { enum: string[] } } } };
    };

    expect(schema.properties.reporters.properties.cascade.enum).toEqual(["roots", "full"]);
  });

  it("names the roots and what falls by default, and every member in full", () => {
    if (held === undefined) {
      throw new Error("the fixture's dead class has no component");
    }

    expect(listing(held, "roots")).toEqual({
      roots: held.roots,
      members: [],
      symbolCount: 3,
      deletableLines: 8,
    });
    expect(listing(held, "full").members).toEqual(held.members);
  });
});

describe("a chain of dead declarations far longer than any call stack", () => {
  const LINKS = 100_000;

  it("is walked without growing the call stack, as one component rooted at its head", () => {
    const path = "src/chain.ts";
    const symbols: InventorySymbol[] = Array.from({ length: LINKS }, (_unused, index) => ({
      id: `${path}:${String(index + 1)}:1`,
      ref: `ts://@example/memory/${path}#link${String(index)}`,
      name: `link${String(index)}`,
      kind: "function",
      position: { path, line: index + 1, column: 1 },
      endLine: index + 1,
      parent: "",
      exported: false,
      visibility: "public",
      static: false,
    }));
    const references: Reference[] = symbols.slice(1).map((symbol, index) => ({
      from: symbols[index]?.id ?? "",
      to: symbol.id,
      position: symbol.position,
      use: "read",
      resolution: "batch",
      test: false,
    }));
    const result = sweep(
      matrixOf([{ configuration: "memory", symbols, references, roots: [], testFiles: [] }]),
      policyOf({ marked: [], mode: { production: true } }),
    );

    expect(result.components.length, "every link falls with the head").toBe(1);
    expect(result.components[0]?.roots, "the head is where the deletion starts").toEqual([
      symbols[0]?.id,
    ]);
    expect(result.components[0]?.members.length, "and the whole chain falls with it").toBe(LINKS);
  });
});

describe("the held declarations of an enum", () => {
  const path = "src/tier.ts";
  const symbol = (
    line: number,
    name: string,
    kind: InventorySymbol["kind"],
    parent: string,
  ): InventorySymbol => ({
    id: `${path}:${String(line)}:1`,
    ref: `ts://@example/memory/${path}#${name}`,
    name,
    kind,
    position: { path, line, column: 1 },
    endLine: line,
    parent,
    exported: false,
    visibility: "public",
    static: false,
  });
  const main = symbol(1, "main", "function", "");
  const tier = symbol(2, "Tier", "enum", "");
  const [base, next, alias, top, paused, closed] = (
    ["Base", "Next", "Alias", "Top", "Paused", "Closed"] as const
  ).map((name, index) => symbol(index + 3, `Tier.${name}`, "enum-member", tier.id));
  const read = (from: InventorySymbol, to: InventorySymbol | undefined): Reference => ({
    from: from.id,
    to: to?.id ?? "",
    position: from.position,
    use: "read",
    resolution: "batch",
    test: false,
  });

  /** Each component as its member names, whether it is held, and the lines it deletes. */
  function components(withDependents: boolean): string[] {
    const symbols = [main, tier, base, next, alias, top, paused, closed].filter(
      (one): one is InventorySymbol => one !== undefined,
    );
    const result = sweep(
      matrixOf([
        {
          configuration: "memory",
          symbols,
          references: [read(main, tier), read(main, top), read(alias ?? main, next)],
          roots: [{ id: main.id, kind: "entry-file", source: "" }],
          testFiles: [],
          ...(withDependents
            ? {
                dependents: new Map([
                  [base?.id ?? "", [next?.id ?? ""]],
                  [alias?.id ?? "", [top?.id ?? ""]],
                  [paused?.id ?? "", [closed?.id ?? ""]],
                ]),
              }
            : {}),
        },
      ]),
      policyOf({ marked: [], mode: { production: true } }),
    );
    const names = new Map(symbols.map((one) => [one.id, one.name]));
    return result.components.map(
      (one) =>
        `${one.members.map((id) => names.get(id) ?? id).join(",")} held=${String(one.held)} lines=${String(one.deletableLines)} roots=${one.roots.map((id) => names.get(id) ?? id).join(",")}`,
    );
  }

  it("holds a member a live member depends on, what it names and what precedes it, and joins a dead member to its dead dependents", () => {
    expect(components(true)).toEqual([
      "Tier.Base held=true lines=0 roots=Tier.Base",
      "Tier.Next,Tier.Alias held=true lines=0 roots=Tier.Alias",
      "Tier.Paused,Tier.Closed held=false lines=2 roots=Tier.Paused,Tier.Closed",
    ]);
  });

  it("holds nothing and joins nothing where no member has a dependent", () => {
    expect(components(false)).toEqual([
      "Tier.Base held=false lines=1 roots=Tier.Base",
      "Tier.Next,Tier.Alias held=false lines=2 roots=Tier.Alias",
      "Tier.Paused held=false lines=1 roots=Tier.Paused",
      "Tier.Closed held=false lines=1 roots=Tier.Closed",
    ]);
  });
});

describe("the components of a hand-built graph", () => {
  /** One function of `path` at its own line. */
  const declared = (path: string, line: number, name: string): InventorySymbol => ({
    id: `${path}:${String(line)}:1`,
    ref: `ts://@example/memory/${path}#${name}`,
    name,
    kind: "function",
    position: { path, line, column: 1 },
    endLine: line,
    parent: "",
    exported: false,
    visibility: "public",
    static: false,
  });
  const read = (from: InventorySymbol, to: InventorySymbol): Reference => ({
    from: from.id,
    to: to.id,
    position: from.position,
    use: "read",
    resolution: "batch",
    test: from.position.path.endsWith(".test.ts"),
  });

  /**
   * Each component of `symbols`, every one dead, as its members and its roots by name.
   * `flags` marks a declaration a test of dead code or an unreferenced test declaration.
   */
  function components(
    symbols: readonly InventorySymbol[],
    references: readonly Reference[],
    flags: Readonly<Record<string, "of-dead-code" | "unreferenced">> = {},
  ): string[] {
    const graph = graphOf(symbols, references, [], ["src/a.test.ts"]);
    const found = componentsOf(
      graph,
      symbols.map(() => true),
      symbols.map((symbol) => flags[symbol.name] === "of-dead-code"),
      symbols.map((symbol) => flags[symbol.name] === "unreferenced"),
    );
    const names = new Map(symbols.map((symbol) => [symbol.id, symbol.name]));
    const spelled = (ids: readonly string[]): string =>
      ids.map((id) => names.get(id) ?? id).join(",");
    return found.map((one) => `${spelled(one.members)} roots=${spelled(one.roots)}`);
  }

  it("roots every member of a ring, however long", () => {
    const ring = ["first", "second", "third", "fourth"].map((name, index) =>
      declared("src/a.ts", index + 1, name),
    );
    const references = ring.map((one, index) => read(one, ring[(index + 1) % ring.length] ?? one));

    expect(components(ring, references)).toEqual([
      "first,second,third,fourth roots=first,second,third,fourth",
    ]);
  });

  it("keeps an unreferenced test declaration with the test declarations it references, apart from the production code it references", () => {
    const subject = declared("src/a.ts", 1, "subject");
    const test = declared("src/a.test.ts", 1, "test");
    const helper = declared("src/a.test.ts", 2, "helper");

    expect(
      components([subject, test, helper], [read(test, subject), read(test, helper)], {
        test: "unreferenced",
        helper: "unreferenced",
      }),
    ).toEqual(["subject roots=subject", "test,helper roots=test"]);
  });

  it("roots a test of dead code with the production subjects it exercises, and not with a test declaration it references", () => {
    const subject = declared("src/a.ts", 1, "subject");
    const test = declared("src/a.test.ts", 1, "test");
    const helper = declared("src/a.test.ts", 2, "helper");

    expect(
      components([subject, test, helper], [read(test, subject), read(test, helper)], {
        test: "of-dead-code",
        helper: "of-dead-code",
      }),
    ).toEqual(["subject,test,helper roots=subject,test"]);
  });
});

// The cases above isolate their rule from serialization-contract; this one runs the
// default configuration, the class on, over this family's own shape: the open retention
// removes only the findings of data members it holds back and adds none.
describe("the open retention under the default configuration", () => {
  it("removes only data-member findings, and adds none, over a dead component of two functions beside a class's member", () => {
    expect(
      openFiltered({
        "main.ts":
          "function a(): void { b(); }\nfunction b(): void { a(); }\nclass K { spare = 1; }\nconsole.log(new K());\n",
      }),
    ).toEqual({ removed: ["DS1003 K.spare"], added: [] });
  }, 60_000);
});
