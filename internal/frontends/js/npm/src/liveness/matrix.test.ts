import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { nodeHost } from "../node-host.ts";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { runSweep, type RunSweep } from "../analysis.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";

const TARGET = fixture("projects", "two-configurations");

/** The fixture's configuration document, resolved. */
function fixtureConfig(): ReturnType<typeof resolve> {
  const document = join(TARGET, "deadset.json");
  return resolve({ repository: { text: readFileSync(document, "utf8"), label: document } });
}

/** One sweep of the fixture, with each declaration spelled by its file and display name. */
interface Swept {
  readonly swept: RunSweep;
  readonly names: ReadonlyMap<string, string>;
}

/**
 * The fixture whose two compiler configurations share one module, swept in the mode a
 * report is built in.
 */
function sweptFixture(): Swept {
  const host = nodeHost();
  const swept = runSweep(
    openEngine({ collectTiming: false }),
    host,
    scopeForDir(host, TARGET),
    fixtureConfig().config,
    { marked: [], mode: { production: true } },
  );
  return {
    swept,
    names: new Map(
      swept.matrix.union.symbols.map((symbol) => [
        symbol.id,
        `${symbol.position.path}#${symbol.name}`,
      ]),
    ),
  };
}

/** Each candidate of the run, with the configurations it is dead in. */
function candidates({ swept, names }: Swept): string[] {
  return swept.sweep.candidates.map(
    (candidate) =>
      `${names.get(candidate.id) ?? candidate.id} ${candidate.configurations.join(",")}`,
  );
}

describe("a run over two compiler configurations", () => {
  it("names the configurations in the order the matrix lists them", () => {
    expect(
      sweptFixture().swept.matrix.configurations,
      "the scripts' configuration first, as declared",
    ).toEqual(["scripts", "app"]);
  });

  it("reports only what is dead in every configuration that holds it, naming each", () => {
    expect(
      candidates(sweptFixture()),
      "a function only the script uses is dead in the application and live in the " +
        "scripts' configuration, so it is no candidate, and the same holds the other way",
    ).toEqual([
      "src/main.ts#appOnlyDead app",
      "src/shared.ts#deadEverywhere scripts,app",
      "src/shared.ts#deadCaller scripts,app",
      "src/shared.ts#deadCallee scripts,app",
    ]);
  });

  it("records the relations that hold a declaration live in any configuration", () => {
    const { swept, names } = sweptFixture();
    const id = [...names].find(([, name]) => name === "src/shared.ts#usedByScript")?.[0] ?? "";

    expect(
      swept.sweep.liveUnder.get(id),
      "dead under both in the application, live under both in the scripts' configuration",
    ).toEqual(["reference-counting", "reachability"]);
  });

  it("holds each declaration in the configurations whose project compiles its file", () => {
    const { swept } = sweptFixture();
    const heldIn = (name: string): readonly string[] => {
      const at = swept.matrix.union.symbols.findIndex(
        (symbol) => `${symbol.position.path}#${symbol.name}` === name,
      );
      return swept.matrix.heldIn[at] ?? [];
    };

    expect(heldIn("src/shared.ts#usedByScript")).toEqual(["scripts", "app"]);
    expect(heldIn("src/main.ts#appOnlyLive"), "judged in the one project that holds it").toEqual([
      "app",
    ]);
  });

  it("counts a reference both configurations make at one position once", () => {
    const { swept, names } = sweptFixture();
    const callee = swept.sweep.candidates.find(
      (candidate) => names.get(candidate.id) === "src/shared.ts#deadCallee",
    );

    expect(callee?.productionRefs, "one call, compiled by both configurations").toBe(1);
    expect(callee?.relation).toBe("reachability");
  });

  it("groups the run's dead set into components once, each identifier once", () => {
    const { swept, names } = sweptFixture();
    const components = swept.sweep.components;
    const ids = components.map((component) => component.id);

    expect(new Set(ids).size, `one identifier per component of the run: ${ids.join(" ")}`).toBe(
      ids.length,
    );
    expect(
      components.map((component) => component.members.map((id) => names.get(id) ?? id)),
    ).toEqual([
      ["src/main.ts#appOnlyDead"],
      ["src/shared.ts#deadEverywhere"],
      ["src/shared.ts#deadCaller", "src/shared.ts#deadCallee"],
    ]);
    expect(components.map((component) => component.id)).toEqual([
      "deadset-ts/c-0001",
      "deadset-ts/c-0002",
      "deadset-ts/c-0003",
    ]);
  });

  it("admits a test of dead code only when its subjects are dead in the whole run", () => {
    const target = fixture("projects", "test-of-code-live-elsewhere");
    const host = nodeHost();
    const document = join(target, "deadset.json");
    const swept = runSweep(
      openEngine({ collectTiming: false }),
      host,
      scopeForDir(host, target),
      resolve({ repository: { text: readFileSync(document, "utf8"), label: document } }).config,
      { marked: [], mode: { production: true } },
    );
    const names = new Map(swept.matrix.union.symbols.map((symbol) => [symbol.id, symbol.name]));
    const admitted = swept.sweep.candidates
      .filter((candidate) => candidate.testOfDeadCode)
      .map((candidate) => names.get(candidate.id));

    expect(
      admitted,
      "the application's configuration alone finds usedByScript dead, while the scripts' " +
        "configuration uses it, so the test of it is no test of dead code",
    ).toEqual(["checksTheDeadValue"]);
  });
});
