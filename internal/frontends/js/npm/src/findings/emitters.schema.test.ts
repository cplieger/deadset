import {
  cpSync,
  existsSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  renameSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { emitterInputOf, findingsOf } from "../../__test-helpers__/emitter-input.ts";
import { SYMBOL_SUBJECTS } from "../contract/contract.generated.ts";
import { positionKey } from "../position.ts";
import { codesOf } from "./codes.ts";
import type { EmitterInput } from "./emitter.ts";
import { EMITTERS } from "./emitters.ts";
import { contractDocument, fixture, ROOT } from "../../__test-helpers__/fixtures.ts";
import { schemaRefusals } from "../schema.ts";
import type { CompletedFinding } from "../finding.ts";
import { wireFinding } from "../report.ts";
import { resolve } from "../resolve.ts";

const validate = schemaRefusals(
  { "finding.schema.json": contractDocument("finding.schema.json") },
  "finding.schema.json",
);

/** A finding of the minimal shape the finding schema admits, for the validator's own cases. */
const ADMITTED = {
  code: "DS1002",
  kind: "unused-unexported",
  language: "ts",
  position: { path: "src/a.ts", line: 1, column: 1, end_line: 1 },
  symbol: { ref: "ts://@example/app/src/a.ts#a", kind: "function", name: "a", size_lines: 1 },
  reachability_class: "certain",
  confidence: "certain",
  liveness_relation: "reference-counting",
  test_only: false,
  generated: false,
  component: { id: "deadset-ts/c-1", root: true, symbol_count: 1, deletable_lines: 1 },
  retained_by: [],
  configurations: ["tsconfig.json"],
  consumers_loaded: [],
  fixability: "deletable",
  severity: "deny",
  message: "unexported function has no reference in the target",
  details: {},
};

describe("the finding schema's validator", () => {
  it("admits a finding the schema admits", () => {
    expect(validate(ADMITTED)).toEqual([]);
  });

  it.each([
    ["a required member is missing", { ...ADMITTED, severity: undefined }],
    ["a live subject's code carries a relation", { ...ADMITTED, code: "DS1503" }],
    [
      "a code carries a details member another code owns",
      { ...ADMITTED, details: { write_positions: [ADMITTED.position] } },
    ],
    [
      "a member the schema does not declare is present",
      { ...ADMITTED, component: { ...ADMITTED.component, size: 1 } },
    ],
  ])("refuses a finding in which %s", (_what, finding) => {
    expect(validate(JSON.parse(JSON.stringify(finding)))).not.toEqual([]);
  });
});

/** The bound on one case, which loads one whole target. */
const LOAD_TIMEOUT = 60_000;

/** The bound on the case that loads the repository's own source, the largest target here. */
const SOURCE_TIMEOUT = 180_000;

/** Whether a corpus fixture's run ends with a setup failure, which leaves no finding to check. */
function endsInSetupFailure(name: string): boolean {
  const expectation = JSON.parse(
    readFileSync(fixture("corpus", name, "expect.json"), "utf8"),
  ) as Record<string, unknown>;
  return expectation["setup_failure"] !== undefined;
}

/**
 * Every fixture the suite analyzes: every project fixture, and every corpus fixture with a
 * TypeScript rendering that a run analyzes to the end.
 */
function targets(): [string, string][] {
  const projects = readdirSync(fixture("projects")).map((name): [string, string] => [
    `projects/${name}`,
    fixture("projects", name),
  ]);
  const corpus = readdirSync(fixture("corpus"))
    .filter((name) => existsSync(fixture("corpus", name, "ts")) && !endsInSetupFailure(name))
    .map((name): [string, string] => [`corpus/${name}`, fixture("corpus", name, "ts", "target")]);
  return [...projects, ...corpus];
}

/**
 * Every declaration two findings of the emitters name, and every declaration two code
 * tables give a code: each subject is reported once, under the most specific code.
 */
function reportedTwice(input: EmitterInput): string[] {
  const named = new Map<string, string[]>();
  for (const emit of EMITTERS.values()) {
    for (const finding of emit(input)) {
      if (SYMBOL_SUBJECTS[finding.symbol.kind as keyof typeof SYMBOL_SUBJECTS] === "declaration") {
        const key = positionKey(finding.position);
        named.set(key, [...(named.get(key) ?? []), finding.code]);
      }
    }
  }
  const { dead, fallen, live } = codesOf(input);
  const tabled = [...dead.keys()].filter((id) => fallen.has(id) || live.has(id));
  return [
    ...[...named].flatMap(([key, codes]) =>
      codes.length > 1 ? [`${key} reported as ${codes.join(" and ")}`] : [],
    ),
    ...tabled.map((id) => `${id} given a code by two tables`),
  ];
}

describe("every finding the table reports", () => {
  const copies: string[] = [];
  afterAll(() => {
    for (const copy of copies) {
      rmSync(copy, { recursive: true, force: true });
    }
  });

  /**
   * The target as the analysis reads it. A fixture keeping its dependency directory under
   * `installed/`, inside the target or beside it at the rendering root, is copied with that
   * directory moved where the package manager puts it.
   */
  const readable = (target: string): string => {
    const holder = [target, dirname(target)].find((dir) => existsSync(join(dir, "installed")));
    if (holder === undefined) {
      return target;
    }
    const copy = mkdtempSync(join(tmpdir(), "deadset-ts-schema-"));
    copies.push(copy);
    cpSync(holder, copy, { recursive: true });
    renameSync(join(copy, "installed"), join(copy, "node_modules"));
    return holder === target ? copy : join(copy, basename(target));
  };

  const violations = (root: string): string[] => {
    const path = join(root, "deadset.json");
    const document = existsSync(path)
      ? readFileSync(path, "utf8")
      : JSON.stringify({ target: { kind: "application" } });
    const input = emitterInputOf(
      root,
      resolve({ repository: { text: document, label: path } }).config,
    );
    const findings: readonly CompletedFinding[] = findingsOf(input);
    return [
      ...findings.flatMap((finding) =>
        validate(wireFinding(finding)).map(
          (error) => `${finding.code} ${finding.symbol.name} ${error}`,
        ),
      ),
      ...reportedTwice(input),
    ];
  };

  it.each(targets())(
    "over %s meets the finding schema and names each subject once",
    { timeout: LOAD_TIMEOUT },
    (_label, target) => {
      expect(violations(readable(target))).toEqual([]);
    },
  );

  // The whole repository reports nothing, so its own source is read without the tests and
  // the entry files that keep it live, which leaves findings of several codes to check.
  it(
    "over the repository's source without its tests meets the finding schema and names each subject once",
    { timeout: SOURCE_TIMEOUT },
    () => {
      const copy = mkdtempSync(join(tmpdir(), "deadset-ts-schema-"));
      copies.push(copy);
      cpSync(join(ROOT, "src"), join(copy, "src"), {
        recursive: true,
        filter: (from) => !from.endsWith(".test.ts"),
      });
      cpSync(join(ROOT, "package.json"), join(copy, "package.json"));
      const tsconfig = JSON.parse(readFileSync(join(ROOT, "tsconfig.json"), "utf8")) as object;
      writeFileSync(
        join(copy, "tsconfig.json"),
        JSON.stringify({ ...tsconfig, include: ["src/**/*.ts"], exclude: [] }),
      );
      writeFileSync(join(copy, "deadset.json"), JSON.stringify({ target: { kind: "library" } }));
      symlinkSync(join(ROOT, "node_modules"), join(copy, "node_modules"), "dir");

      expect(violations(copy)).toEqual([]);
    },
  );
});
