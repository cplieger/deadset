import { describe, expect, it } from "vitest";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { readRunOf, type ReadRun } from "../../__test-helpers__/host.ts";
import type { Finding } from "../contract/report.generated.ts";

const TARGET = fixture("projects", "two-configurations");

/** The fixture whose two compiler configurations share one module, read and published. */
function runOf(target = TARGET): ReadRun {
  return readRunOf(target, { minConfidence: "possible" });
}

/** A finding spelled by its file, its name and the configurations it names. */
function spelled(finding: Finding): string {
  return `${finding.code} ${finding.position.path}#${finding.symbol.name} ${finding.configurations.join(",")}`;
}

/** The finding about `name`, a `file#name` spelling. */
function findingOf(findings: readonly Finding[], name: string): Finding | undefined {
  return findings.find((finding) => `${finding.position.path}#${finding.symbol.name}` === name);
}

describe("a run over two compiler configurations", () => {
  it("names the configurations in the order the matrix lists them", () => {
    expect(
      runOf().read.input.run.matrix.configurations,
      "the scripts' configuration first, as declared",
    ).toEqual(["scripts", "app"]);
  });

  it("reports only what is dead in every configuration that holds it, naming each", () => {
    expect(
      runOf().report.findings.map(spelled),
      "a function only the script uses is dead in the application and live in the " +
        "scripts' configuration, so it is not reported, and the same holds the other way",
    ).toEqual([
      "DS1002 src/main.ts#appOnlyDead app",
      "DS1001 src/shared.ts#deadEverywhere app,scripts",
      "DS1001 src/shared.ts#deadCaller app,scripts",
      "DS1002 src/shared.ts#deadCallee app,scripts",
    ]);
  });

  it("holds each declaration in the configurations whose project compiles its file", () => {
    const { matrix } = runOf().read.input.run;
    const heldIn = (name: string): readonly string[] => {
      const at = matrix.union.symbols.findIndex(
        (symbol) => `${symbol.position.path}#${symbol.name}` === name,
      );
      return matrix.heldIn[at] ?? [];
    };

    expect(heldIn("src/shared.ts#usedByScript")).toEqual(["scripts", "app"]);
    expect(heldIn("src/main.ts#appOnlyLive"), "judged in the one project that holds it").toEqual([
      "app",
    ]);
  });

  it("reads a callee both configurations call from one dead caller by reachability", () => {
    const callee = findingOf(runOf().report.findings, "src/shared.ts#deadCallee");

    expect(callee?.liveness_relation).toBe("reachability");
  });

  it("groups the run's dead set into components, each identifier once", () => {
    const { findings } = runOf().report;
    const members = new Map<string, string[]>();
    for (const finding of findings) {
      const one = members.get(finding.component.id) ?? [];
      one.push(`${finding.position.path}#${finding.symbol.name}`);
      members.set(finding.component.id, one);
    }

    expect([...members.values()]).toEqual([
      ["src/main.ts#appOnlyDead"],
      ["src/shared.ts#deadEverywhere"],
      ["src/shared.ts#deadCaller", "src/shared.ts#deadCallee"],
    ]);
  });

  it("reports a test of dead code only when its subjects are dead in the whole run", () => {
    const { findings } = runOf(fixture("projects", "test-of-code-live-elsewhere")).report;

    expect(
      findings.filter((finding) => finding.code === "DS1103").map((one) => one.symbol.name),
      "the application's configuration alone finds usedByScript dead, while the scripts' " +
        "configuration uses it, so the test of it is no test of dead code",
    ).toEqual(["checksTheDeadValue"]);
  });
});
