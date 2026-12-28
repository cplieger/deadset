import { rmSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it, onTestFinished } from "vitest";
import { componentFilesOf } from "../__test-helpers__/detected.ts";
import { readRunOf, type ReadBy, type ReadRun } from "../__test-helpers__/host.ts";
import { nodeHost } from "./node-host.ts";
import { TSCONFIG, writeProject } from "../__test-helpers__/projects.ts";
import { readEmitterRun, runAnalysis } from "./analysis.ts";
import type { Finding } from "./contract/report.generated.ts";
import type { Inputs } from "./config.ts";
import { DETECTORS } from "./exemptions/detectors.ts";
import type { Detector, Detectors } from "./exemptions/lifecycle.ts";
import type { TSExemptionClass } from "./exemptions/classes.ts";
import { Unanswerable } from "./query.ts";
import { resolve } from "./resolve.ts";
import { scopeForDir } from "./scope.ts";
import { openEngine, type Engine } from "./session.ts";

/** Writes one tree for the case, removed when the case ends. */
function written(files: Readonly<Record<string, string>>): string {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  return root;
}

/** The configuration and provenance a repository document resolves to, beside any other input. */
function configured(repository: unknown, inputs: Inputs = {}): ReturnType<typeof resolve> {
  return resolve({
    repository: { text: JSON.stringify(repository), label: "deadset.json" },
    ...inputs,
  });
}

/** An application whose only entry is `src/main.ts`. */
const APPLICATION = { target: { kind: "application" }, ts: { entry_files: ["src/main.ts"] } };

const PRODUCTION = { production: true };

/** A compiler configuration holding the files its include names. */
function including(...include: readonly string[]): string {
  return TSCONFIG.replace('"**/*.ts"', include.map((one) => JSON.stringify(one)).join(", "));
}

/**
 * An engine whose checker fails, as a server panic, every question about the name at one
 * of `sites`, each a file below the root and the text the name follows.
 */
function failingAt(
  files: Readonly<Record<string, string>>,
  sites: readonly (readonly [string, string])[],
): Engine {
  const real = openEngine({ collectTiming: false });
  onTestFinished(() => {
    real.close();
  });
  // A location is a node's full start, before the space that leads it; the run reads a
  // copy of the tree, so a location is matched by its path below the copy's root.
  const locations = sites.map(
    ([path, before]) => `/${path}:${String((files[path] ?? "").indexOf(before) + before.length)}`,
  );
  return {
    ...real,
    ask: (accessor, asked, question) => {
      if (
        accessor === "getSymbolAtLocation" &&
        asked().some((location) => locations.some((one) => location.endsWith(one)))
      ) {
        throw new Error("panic: interface conversion: checker.TypeData is *checker.TypeReference");
      }
      return real.ask(accessor, asked, question);
    },
  };
}

/** A detector holding back each declaration of the project named, at its own site. */
function holding(detail: string, ...names: readonly string[]): Detector {
  return ({ held }) =>
    held.symbols
      .filter((symbol) => names.includes(symbol.name))
      .map((symbol) => ({ id: symbol.id, detail, site: symbol.position }));
}

/** The codes about a dead declaration. */
const DEAD_CODE = /^DS1[0-3]\d\d$/u;

/** The reference of every declaration of `ids` in one run's graph, in order. */
function refsOf({ read }: ReadRun, ids: readonly string[]): readonly string[] {
  const { union } = read.input.run.matrix;
  return ids.map((id) => union.symbols[union.at(id)]?.ref ?? id);
}

/** The declarations an unanswered question or a guessed reference holds, in site order. */
function heldOf(run: ReadRun): readonly string[] {
  const { matrix, held } = run.read.input.run;
  return refsOf(
    run,
    matrix.union.symbols.flatMap((symbol) => (held.has(symbol.id) ? [symbol.id] : [])),
  );
}

/** The reference of each declaration the host reports dead, in the report's order. */
function deadRefs(findings: readonly Finding[]): readonly string[] {
  return findings.filter((one) => DEAD_CODE.test(one.code)).map((one) => one.symbol.ref);
}

/** The members of each component the report names, by reference, in the report's order. */
function componentsOf(findings: readonly Finding[]): readonly (readonly string[])[] {
  const members = new Map<string, string[]>();
  for (const finding of findings.filter((one) => DEAD_CODE.test(one.code))) {
    const one = members.get(finding.component.id) ?? [];
    one.push(finding.symbol.ref);
    members.set(finding.component.id, one);
  }
  return [...members.values()];
}

/** How a written tree is read: under `repository`, every finding published, beside `by`. */
function byDocument(repository: unknown, by: ReadBy = {}): ReadBy {
  return {
    document: JSON.stringify(repository),
    serialization: true,
    minConfidence: "possible",
    ...by,
  };
}

/** A library, whose published declarations a caller outside the analysis may use. */
const LIBRARY = { target: { kind: "library" } };

/** No detector: what the run judges with no exemption record. */
const NO_DETECTORS: Detectors = new Map();

describe("the projects a run composes", () => {
  it("skip the statement a type error is in and analyze every project", () => {
    const root = writeProject({
      "tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"src/**/*.ts"'),
      "src/main.ts": "export const value = 1;\n",
      "broken/tsconfig.json": TSCONFIG,
      "broken/broken.ts": "export const wrong: number = 'text';\n",
    });
    try {
      const { read, report } = readRunOf(
        root,
        byDocument({
          target: { kind: "application" },
          analysis: {
            configurations: [
              { id: "app", project: "tsconfig.json" },
              { id: "broken", project: "broken/tsconfig.json" },
            ],
          },
        }),
      );

      expect(read.input.run.matrix.configurations).toEqual(["app", "broken"]);
      expect(
        report.findings.filter((one) => DEAD_CODE.test(one.code)).map((one) => one.symbol.name),
      ).toEqual(["value"]);
      expect(read.input.run.skipped).toEqual([
        { path: "broken/broken.ts", fromLine: 1, toLine: 1 },
      ]);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  it("are read for the nested packages their files sit in, in path order", () => {
    const root = written({
      "tsconfig.json": JSON.stringify({
        compilerOptions: { strict: true, module: "NodeNext", noEmit: true },
        files: ["pkgs/zeta/main.ts", "pkgs/alpha/main.ts"],
      }),
      "pkgs/zeta/package.json": '{ "name": "zeta" }\n',
      "pkgs/zeta/main.ts": "export const zeta = 1;\n",
      "pkgs/alpha/package.json": '{ "name": "alpha" }\n',
      "pkgs/alpha/main.ts": "export const alpha = 1;\n",
    });
    const host = nodeHost();
    const { config } = configured({ target: { kind: "application" } });

    const run = readEmitterRun(
      openEngine({ collectTiming: false }),
      host,
      scopeForDir(host, root),
      config,
      PRODUCTION,
      DETECTORS,
    );

    expect(run.nestedDirs).toEqual([join(root, "pkgs", "alpha"), join(root, "pkgs", "zeta")]);
    expect(run.memberDirs).toEqual([]);
  });
});

describe("the gap an unanswered question leaves", () => {
  const WORK = [
    "export function run(): number {",
    "  return helper();",
    "}",
    "function helper(): number {",
    "  return inner();",
    "}",
    "function inner(): number {",
    "  return 1;",
    "}",
    "export function deadCaller(): number {",
    "  return zed();",
    "}",
    "function zed(): number {",
    "  return 2;",
    "}",
    "export function unused(): number {",
    "  return 3;",
    "}",
    "export function other(): number {",
    "  return 4;",
    "}",
    "",
  ].join("\n");
  const FILES = {
    "src/main.ts": 'import { other, run } from "./work.js";\n\nconsole.log(run() + other());\n',
    "src/work.ts": WORK,
  };

  it("holds what an unanswered reference names, what makes it, and what only it keeps live", () => {
    const root = written(FILES);
    const engine = failingAt(FILES, [
      ["src/work.ts", "  return"],
      ["src/work.ts", "deadCaller(): number {\n  return"],
    ]);

    const run = readRunOf(root, byDocument(APPLICATION, { engine }));
    const { report } = run;

    expect(heldOf(run)).toEqual([
      "ts://./src/work.ts#run",
      "ts://./src/work.ts#helper",
      "ts://./src/work.ts#inner",
      "ts://./src/work.ts#deadCaller",
      "ts://./src/work.ts#zed",
    ]);
    expect(
      deadRefs(report.findings),
      "a held declaration is not reported, so it joins no component",
    ).toEqual(["ts://./src/work.ts#unused"]);
    expect(componentsOf(report.findings)).toEqual([["ts://./src/work.ts#unused"]]);
  });

  it("holds every declaration whose deprecation marker went unread", () => {
    const files = {
      "src/main.ts": 'import { old } from "./old.js";\n\nconsole.log(old());\n',
      "src/old.ts":
        "/** @deprecated Use another. */\nexport function old(): number {\n  return 1;\n}\n\nexport function other(): number {\n  return 2;\n}\n",
    };
    const root = written(files);
    const host = nodeHost();
    const { config } = configured(APPLICATION);
    const real = openEngine({ collectTiming: false });
    const engine: Engine = {
      ...real,
      ask: (accessor, asked, question) => {
        if (accessor === "getJsDocTags") {
          throw new Error(
            "panic: interface conversion: checker.TypeData is *checker.TypeReference",
          );
        }
        return real.ask(accessor, asked, question);
      },
    };

    const run = readEmitterRun(
      engine,
      host,
      scopeForDir(host, root),
      config,
      PRODUCTION,
      DETECTORS,
    );

    expect(run.unansweredHeld).toEqual(["src/old.ts:2:17", "src/old.ts:6:17"]);
  });
});

describe("the gap a detector that could not finish leaves", () => {
  it("holds what the stopped class holds back and what only that keeps live, beside what the records that hold keep", () => {
    const root = written({
      "src/main.ts": "console.log(1);\n",
      "src/held.ts": [
        "export function kept(): number {",
        "  return keptDep();",
        "}",
        "function keptDep(): number {",
        "  return 1;",
        "}",
        "export class Widget {",
        "  render(): number {",
        "    return paint();",
        "  }",
        "}",
        "function paint(): number {",
        "  return 2;",
        "}",
        "",
      ].join("\n"),
    });
    const detectors: Detectors = new Map<TSExemptionClass, Detector>([
      ["decorator", holding("named by @register", "kept")],
      [
        "framework-lifecycle",
        () => {
          throw new Unanswerable();
        },
      ],
    ]);

    const run = readRunOf(root, byDocument(APPLICATION, { detectors }));
    const { report } = run;

    expect(heldOf(run)).toEqual(["ts://./src/held.ts#Widget.render", "ts://./src/held.ts#paint"]);
    expect(deadRefs(report.findings)).toEqual(["ts://./src/held.ts#Widget"]);
    expect(
      run.read.input.run.exempt.map((one) => `${refsOf(run, [one.id]).join("")} ${one.class}`),
    ).toEqual([
      "ts://./src/held.ts#kept decorator",
      "ts://./src/held.ts#Widget.render framework-lifecycle",
    ]);
  });
});

describe("the records a run retains", () => {
  it("retain a live declaration nothing the mode counts reads, beside the dead ones", () => {
    const root = written({
      "src/main.ts": [
        'import { Settings } from "./settings.js";',
        "",
        "const made = new Settings();",
        "made.level = 1;",
        "made.shown = 2;",
        "made.tested = 3;",
        "console.log(made.shown);",
        "",
      ].join("\n"),
      "src/settings.ts":
        "export class Settings {\n  level = 0;\n  shown = 0;\n  tested = 0;\n  unset = 0;\n}\n",
      "src/settings.test.ts":
        'import { Settings } from "./settings.js";\n\nconsole.log(new Settings().tested);\n',
    });
    const detectors: Detectors = new Map<TSExemptionClass, Detector>([
      [
        "serialization-contract",
        holding(
          "passed to JSON.stringify",
          "Settings.level",
          "Settings.shown",
          "Settings.tested",
          "Settings.unset",
        ),
      ],
    ]);

    const reported = (by: Detectors): readonly string[] =>
      deadRefs(readRunOf(root, byDocument(APPLICATION, { detectors: by })).report.findings);

    expect(
      reported(NO_DETECTORS),
      "without records, a member only written, only a test reads or nothing reads is dead",
    ).toEqual([
      "ts://./src/settings.ts#Settings.level",
      "ts://./src/settings.ts#Settings.tested",
      "ts://./src/settings.ts#Settings.unset",
    ]);
    expect(reported(detectors), "the records retain each of them").toEqual([]);
  });

  it("count evidence a test file holds as that file's test read under a production mode", () => {
    const root = written({
      "src/main.ts": "console.log(1);\n",
      "src/lib.ts": "export function heldInATest(): number {\n  return 1;\n}\n",
      "src/lib.test.ts": "export const checked = 1;\n",
    });
    const detectors: Detectors = new Map<TSExemptionClass, Detector>([
      [
        "decorator",
        ({ held }) => {
          const site = held.symbols.find((symbol) => symbol.position.path === "src/lib.test.ts");
          return held.symbols
            .filter((symbol) => symbol.name === "heldInATest" && site !== undefined)
            .map((symbol) => ({
              id: symbol.id,
              detail: "named by @register",
              site: site?.position ?? symbol.position,
            }));
        },
      ],
    ]);

    const { report } = readRunOf(root, byDocument(APPLICATION, { detectors }));

    expect(
      report.findings.map((one) => `${one.code} ${one.symbol.ref} ${String(one.test_only)}`),
    ).toEqual([
      "DS1001 ts://./src/lib.test.ts#checked false",
      "DS1102 ts://./src/lib.ts#heldInATest true",
    ]);
  });
});

describe("the test code of a run", () => {
  it("is every test file a project holds or none does, and the code only test code imports, each project naming what it holds", () => {
    const root = written({
      "tsconfig.json": including("src/**/*.ts"),
      "src/main.ts": 'import { used } from "./lib.js";\n\nconsole.log(used());\n',
      "src/lib.ts": [
        "export function used(): number {",
        "  return 1;",
        "}",
        "export function testedOnly(): number {",
        "  return 2;",
        "}",
        "export function outsideOnly(): number {",
        "  return 3;",
        "}",
        "export function toolOnly(): number {",
        "  return 4;",
        "}",
        "",
      ].join("\n"),
      "src/lib.test.ts": [
        'import { testedOnly } from "./lib.js";',
        'import { zeta } from "./zeta-fixture.js";',
        'import { alpha } from "./alpha-fixture.js";',
        "",
        "console.log(testedOnly() + zeta + alpha);",
        "",
      ].join("\n"),
      "node_modules/vitest/package.json":
        '{ "name": "vitest", "version": "1.0.0", "types": "./index.d.ts" }\n',
      "node_modules/vitest/index.d.ts": "export {};\n",
      "src/zeta-fixture.ts": 'import "vitest";\n\nexport const zeta = 1;\n',
      "src/alpha-fixture.ts": 'import "vitest";\n\nexport const alpha = 2;\n',
      "scripts/outside.test.ts":
        'import { outsideOnly } from "../src/lib.js";\n\nconsole.log(outsideOnly());\n',
      "scripts/tool.ts": 'import { toolOnly } from "../src/lib.js";\n\nconsole.log(toolOnly());\n',
      "tools/tsconfig.json": including("*.ts"),
      "tools/main.ts": "console.log(5);\n",
    });
    const repository = {
      ...APPLICATION,
      analysis: {
        configurations: [
          { id: "app", project: "tsconfig.json" },
          { id: "tools", project: "tools/tsconfig.json" },
        ],
      },
    };

    const { read: analysis, report } = readRunOf(root, byDocument(repository));
    expect(
      analysis.configured.map(
        (one) =>
          `${one.configuration}: ${one.testFiles.join(" ")}; ${(one.supportFiles ?? []).join(" ")}`,
      ),
    ).toEqual([
      "app: src/lib.test.ts scripts/outside.test.ts src/alpha-fixture.ts src/zeta-fixture.ts; src/alpha-fixture.ts src/zeta-fixture.ts",
      "tools: scripts/outside.test.ts; ",
    ]);
    expect(analysis.run.testFileRules.filter((one) => one.matched > 0)).toEqual([
      { rule: "test-file-pattern-1", matched: 2 },
      { rule: "test-support", matched: 2 },
    ]);
    expect(
      report.findings
        .filter((one) => DEAD_CODE.test(one.code))
        .map((one) => `${one.code} ${one.symbol.ref} ${String(one.test_only)}`),
      "a test-support file's declarations are test code, which no finding is about",
    ).toEqual([
      "DS1102 ts://./src/lib.ts#testedOnly true",
      "DS1102 ts://./src/lib.ts#outsideOnly true",
      "DS1001 ts://./src/lib.ts#toolOnly false",
    ]);
  });
});

describe("the findings of a run", () => {
  it("report a configured declaration no project holds, and none a single project holds", () => {
    const root = written({
      "tsconfig.json": including("src/**/*.ts"),
      "src/main.ts":
        'import { encode } from "./codec.js";\n\nconsole.log(JSON.stringify(encode));\n',
      "src/codec.ts": 'export function encode(): string {\n  return "";\n}\n',
      "tools/tsconfig.json": including("*.ts"),
      "tools/main.ts": "console.log(1);\n",
    });
    const repository = {
      ...APPLICATION,
      analysis: {
        configurations: [
          { id: "app", project: "tsconfig.json" },
          { id: "tools", project: "tools/tsconfig.json" },
        ],
      },
      ts: {
        ...APPLICATION.ts,
        serializers: [
          { symbol: "ts://./src/codec.ts#encode" },
          { symbol: "ts://./src/codec.ts#absent" },
        ],
      },
    };

    expect(
      readRunOf(root, byDocument(repository)).report.findings.map(
        (one) => `${one.code} ${one.symbol.ref} ${one.position.path}`,
      ),
    ).toEqual([
      "DS9006 ts://./src/codec.ts#absent deadset.json",
      "DS1602 ts://./tools/main.ts# tools/main.ts",
    ]);
  });

  it("read a part's suppression as marking nothing live", () => {
    const root = written({
      "src/main.ts": "console.log(1);\n",
      "src/hooks.ts": [
        "// deadset:ignore DS1401 -- the hook signature is fixed",
        "export function hook(event: number): number {",
        "  return helper();",
        "}",
        "export function helper(): number {",
        "  return 1;",
        "}",
        "",
      ].join("\n"),
    });
    const { report } = readRunOf(root, byDocument(APPLICATION));

    expect(report.findings.map((one) => `${one.code} ${one.symbol.ref}`)).toEqual([
      "DS1602 ts://./src/hooks.ts#",
      "DS1001 ts://./src/hooks.ts#hook",
      "DS1001 ts://./src/hooks.ts#helper",
    ]);
    expect(report.totals.suppressions_in_effect).toBe(1);
  });
});

describe("the conventions of a run", () => {
  it("are read from the target's manifest and the members below it, each once, and not from a member beside it", () => {
    const manifest = (name: string): string =>
      `${JSON.stringify({ name, private: true, type: "module", devDependencies: { eslint: "10.0.0" } })}\n`;
    const root = written({
      "tsconfig.json": TSCONFIG,
      "package.json":
        '{ "name": "@example/root", "private": true, "workspaces": ["app", "app/inner", "other"] }\n',
      "node_modules/eslint/package.json": '{ "name": "eslint", "version": "10.0.0" }\n',
      "app/package.json": manifest("@example/app"),
      "app/tsconfig.json": TSCONFIG,
      "app/main.ts": "console.log(1);\n",
      "app/inner/package.json": manifest("@example/inner"),
      "app/inner/main.ts": "console.log(2);\n",
      "other/package.json": manifest("@example/other"),
      "other/tsconfig.json": TSCONFIG,
      "other/main.ts": "console.log(3);\n",
    });
    const host = nodeHost();
    const { config } = configured({ target: { kind: "application" } });

    const analysis = runAnalysis(
      openEngine({ collectTiming: false }),
      host,
      scopeForDir(host, join(root, "app")),
      config,
      PRODUCTION,
    );

    expect(analysis.run.conventionsApplied.map((one) => `${one.name} ${one.manifest}`)).toEqual([
      "eslint inner/package.json",
      "eslint package.json",
    ]);
  });
});

describe("the consumers of a run", () => {
  /** A manifest naming one package. */
  const manifest = (name: string, more: Readonly<Record<string, unknown>> = {}): string =>
    `${JSON.stringify({ name, private: true, version: "0.0.0", type: "module", ...more })}\n`;

  it("read a workspace consumer's own files for its references, and fail it on no convention of a member below the target", () => {
    const root = written({
      "package.json": manifest("@example/root", {
        workspaces: ["target", "target/extra", "consumer"],
      }),
      "target/package.json": manifest("@example/target", { main: "./src/lib.ts" }),
      "target/tsconfig.json": including("src/**/*.ts"),
      "target/src/lib.ts":
        "export function used(): number {\n  return 1;\n}\n\nexport function dead(): number {\n  return 2;\n}\n",
      "target/extra/package.json": manifest("@example/extra", {
        devDependencies: { eslint: "10.0.0" },
      }),
      "target/extra/helper.ts": "export const helper = 1;\n",
      "consumer/package.json": manifest("@example/consumer"),
      "consumer/tsconfig.json": including("*.ts"),
      "consumer/main.ts": [
        'import { used } from "../target/src/lib.js";',
        'import { helper } from "../target/extra/helper.js";',
        "",
        "console.log(used() + helper);",
        "",
      ].join("\n"),
    });

    const { read, report } = readRunOf(
      join(root, "target"),
      byDocument(LIBRARY, { consumers: [join(root, "consumer")] }),
    );

    expect(read.run.notBuilt).toEqual([]);
    expect(deadRefs(report.findings)).toEqual(["ts://@example/target/src/lib.ts#dead"]);
  });

  it("hold what a consumer's unanswered reference names", () => {
    const files = {
      "target/package.json": manifest("@example/target", { main: "./lib.ts" }),
      "target/tsconfig.json": TSCONFIG,
      "target/lib.ts":
        "export function used(): number {\n  return 1;\n}\n\nexport function dead(): number {\n  return 2;\n}\n",
      "consumer/package.json": manifest("@example/consumer"),
      "consumer/tsconfig.json": TSCONFIG,
      "consumer/main.ts": 'import { used } from "../target/lib.js";\n\nconsole.log(used());\n',
    };
    const root = written(files);
    const engine = failingAt(files, [["consumer/main.ts", "console.log("]]);
    const by = byDocument(LIBRARY, { consumers: [join(root, "consumer")], engine });

    const run = readRunOf(join(root, "target"), by);
    const { report } = run;

    expect(heldOf(run)).toContain("ts://@example/target/lib.ts#used");
    expect(deadRefs(report.findings)).toEqual(["ts://@example/target/lib.ts#dead"]);
  });

  it("read a consumer's write as a read of what it writes, so no record retains it", () => {
    const root = written({
      "target/package.json": manifest("@example/target", { main: "./lib.ts" }),
      "target/tsconfig.json": TSCONFIG,
      "target/lib.ts":
        "export class Settings {\n  level = 0;\n}\n\nexport function make(): Settings {\n  return new Settings();\n}\n",
      "consumer/package.json": manifest("@example/consumer"),
      "consumer/tsconfig.json": TSCONFIG,
      "consumer/main.ts": 'import { make } from "../target/lib.js";\n\nmake().level = 1;\n',
    });

    expect(
      deadRefs(
        readRunOf(
          join(root, "target"),
          byDocument(LIBRARY, { consumers: [join(root, "consumer")], detectors: NO_DETECTORS }),
        ).report.findings,
      ),
      "without a record the consumer's write keeps the member live",
    ).toEqual([]);
  });
});

describe("the component files of a run", () => {
  it("are listed once each in path order, beside every script start tag no block was read for", () => {
    const root = written({
      "tsconfig.json": including("src/a/*.ts", "src/a/*.vue", "src/z/*.vue"),
      "one/tsconfig.json": JSON.stringify({
        compilerOptions: { strict: true, module: "NodeNext", noEmit: true },
        include: ["../src/z/*.vue"],
      }),
      "src/a/main.ts": "console.log(1);\n",
      "src/a/Alpha.vue": '<script lang="ts">\nexport const alpha = 1;\n</script>\n',
      "src/z/Zed.vue": [
        "<template>",
        "<div>",
        "<script>const notABlock = 1;</script>",
        "</div>",
        "</template>",
        '<script lang="ts">',
        "const kept = 1;",
        "</script>",
        "",
      ].join("\n"),
    });
    const host = nodeHost();
    const { config } = configured({
      target: { kind: "application" },
      ts: { entry_files: ["src/a/main.ts"] },
      analysis: {
        configurations: [
          { id: "one", project: "one/tsconfig.json" },
          { id: "two", project: "tsconfig.json" },
        ],
      },
    });

    const analysis = runAnalysis(
      openEngine({ collectTiming: false, components: { extensions: [".vue"], host } }),
      host,
      scopeForDir(host, root),
      config,
      PRODUCTION,
    );

    expect(componentFilesOf(analysis.configured.flatMap((one) => one.symbols))).toEqual([
      "src/a/Alpha.vue",
      "src/z/Zed.vue",
    ]);
    expect(analysis.run.componentWarnings).toEqual([
      { path: "src/z/Zed.vue", line: 3, reason: "it is inside an element" },
    ]);
  });
});

/** The compiler options every configuration of a written two-configuration case shares. */
const OPTIONS = {
  strict: true,
  target: "ESNext",
  lib: ["ESNext"],
  types: [],
  module: "NodeNext",
  moduleResolution: "nodenext",
  noEmit: true,
  allowImportingTsExtensions: true,
};

/** A compiler configuration over `include`, with `paths` where given. */
function configurationOf(include: readonly string[], paths?: Record<string, string[]>): string {
  return `${JSON.stringify({ compilerOptions: { ...OPTIONS, ...(paths === undefined ? {} : { paths }) }, include })}\n`;
}

/** The run over a written tree under a repository document, every finding published. */
function runOver(
  files: Readonly<Record<string, string>>,
  repository: unknown,
  detectors: Detectors = DETECTORS,
): ReadRun {
  const root = written(files);
  const engine = openEngine({
    collectTiming: false,
    components: { extensions: [".vue"], host: nodeHost() },
  });
  onTestFinished(() => {
    engine.close();
  });
  return readRunOf(root, byDocument(repository, { engine, detectors }));
}

/** The declarations one run reports dead, by reference. */
function candidateRefs(run: ReadRun): readonly string[] {
  return deadRefs(run.report.findings);
}

describe("the run's configurations swept as one graph", () => {
  const two = (a: string, b: string): unknown => ({
    target: { kind: "application" },
    ts: { entry_files: ["src/a-entry.ts"] },
    analysis: {
      configurations: [
        { id: "a", project: a },
        { id: "b", project: b },
      ],
    },
  });

  it("keeps what a file's top level names where one configuration compiles the reference and another runs the file", () => {
    const swept = runOver(
      {
        "package.json": '{ "name": "@example/app", "type": "module" }\n',
        "tsconfig.a.json": configurationOf(["src/a-entry.ts", "src/main.ts"], {
          "@impl": ["./src/impl-a.ts"],
        }),
        "tsconfig.b.json": configurationOf(["src/main.ts"], { "@impl": ["./src/impl-b.ts"] }),
        "src/a-entry.ts": 'import "./main.ts";\n',
        "src/main.ts": 'import { run } from "@impl";\n\nrun();\n',
        "src/impl-a.ts": "export function run(): void {}\n",
        "src/impl-b.ts": "export function run(): void {}\n",
      },
      two("tsconfig.a.json", "tsconfig.b.json"),
    );

    expect(
      candidateRefs(swept),
      "impl-b.ts#run is live: configuration b compiles the call and a runs main.ts",
    ).toEqual([]);
  });

  it("holds live a published declaration one configuration's root reaches and another's code references", () => {
    const swept = runOver(
      {
        "package.json":
          '{ "name": "@example/lib", "type": "module", "exports": { ".": "./src/index.ts" } }\n',
        "tsconfig.lib.json": configurationOf(["src/**/*.ts"]),
        "tsconfig.scripts.json": configurationOf(["scripts/**/*.ts"]),
        "src/index.ts": 'export * from "./lib.ts";\n',
        "src/lib.ts": "export function shared(): number {\n  return 1;\n}\n",
        "scripts/run.ts":
          'import { shared } from "../src/lib.ts";\n\nexport function unusedScript(): number {\n  return shared();\n}\n',
      },
      {
        target: { kind: "library" },
        analysis: {
          configurations: [
            { id: "lib", project: "tsconfig.lib.json" },
            { id: "scripts", project: "tsconfig.scripts.json" },
          ],
        },
      },
    );

    expect(candidateRefs(swept)).toEqual(["ts://@example/lib/scripts/run.ts#unusedScript"]);
  });

  it("retains by a record only what the run without records judges dead", () => {
    const swept = runOver(
      {
        "package.json": '{ "name": "@example/app", "type": "module" }\n',
        "tsconfig.a.json": configurationOf(["src/a-entry.ts", "src/lib.ts"]),
        "tsconfig.b.json": configurationOf(["src/lib.ts"]),
        "src/a-entry.ts": 'import { kept } from "./lib.ts";\n\nconsole.log(kept());\n',
        "src/lib.ts": "export function kept(): number {\n  return 1;\n}\n",
      },
      two("tsconfig.a.json", "tsconfig.b.json"),
      new Map<TSExemptionClass, Detector>([["decorator", holding("named by @register", "kept")]]),
    );

    expect(swept.report.findings, "a record on a live declaration retains nothing").toEqual([]);
  });
});

describe("a test of a declaration programs outside the analysis may call", () => {
  it("is no test of dead code, so it stays out of the declaration's component", () => {
    const swept = runOver(
      {
        "package.json":
          '{ "name": "@example/lib", "type": "module", "exports": { ".": "./src/index.ts" } }\n',
        "src/index.ts": "export function api(): number {\n  return 1;\n}\n",
        "src/index.test.ts":
          'import { api } from "./index.ts";\n\nexport function testApi(): boolean {\n  return api() === 1;\n}\n',
      },
      { target: { kind: "library" } },
    );

    expect(swept.report.findings.filter((one) => one.code === "DS1103")).toEqual([]);
    expect(componentsOf(swept.report.findings)).toEqual([["ts://@example/lib/src/index.ts#api"]]);
  });
});

describe("the top-level bindings of a live component file", () => {
  it("are live, so what only they reference is live and none is a candidate", () => {
    const swept = runOver(
      {
        "package.json": '{ "name": "@example/app", "type": "module" }\n',
        "tsconfig.json": configurationOf(["src/**/*.ts", "src/**/*.vue"]),
        "src/main.ts": 'import View from "./View.vue";\n\nconsole.log(View);\n',
        "src/View.vue": [
          '<script lang="ts">',
          'import { deep } from "./deep.ts";',
          "function helper(): number {",
          "  return deep();",
          "}",
          "</script>",
          "<template><p>{{ 1 }}</p></template>",
          "",
        ].join("\n"),
        "src/deep.ts": "export function deep(): number {\n  return 1;\n}\n",
      },
      APPLICATION,
    );

    expect(componentFilesOf(swept.read.input.run.matrix.union.symbols)).toEqual(["src/View.vue"]);
    expect(candidateRefs(swept)).toEqual([]);
  });
});
