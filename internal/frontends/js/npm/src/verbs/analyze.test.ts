import {
  cpSync,
  lstatSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it, onTestFinished } from "vitest";
import { isolatedFiles, openFiltered } from "../../__test-helpers__/isolated.ts";
import { nodeHost } from "../../bin/node-host.ts";
import { contractDocument, fixture, readFixture, ROOT } from "../../__test-helpers__/fixtures.ts";
import { schemaRefusals } from "../schema.ts";
import { TSCONFIG, writeProject } from "../../__test-helpers__/projects.ts";
import type { Host } from "../host.ts";
import { run, type Writer } from "../run.ts";
import { openEngine, type Engine, type EngineOptions } from "../session.ts";

/** The bound on one case, each of which loads a whole target. */
const LOAD_TIMEOUT = 60_000;

const validate = schemaRefusals(
  {
    "report.schema.json": contractDocument("report.schema.json"),
    "finding.schema.json": contractDocument("finding.schema.json"),
  },
  "report.schema.json",
);

const validateFacts = schemaRefusals(
  {
    "facts.schema.json": contractDocument("facts.schema.json"),
    "finding.schema.json": contractDocument("finding.schema.json"),
  },
  "facts.schema.json",
);

/** The text line's defining expression, read from the Contract's page. */
const LINE = new RegExp(
  /## The expression[\s\S]*?```text\n(?<expression>[^\n]+)\n```/u.exec(
    readFixture("contract", "grammar", "text-line.md"),
  )?.groups?.["expression"] ?? "^$",
);

class MemoryWriter implements Writer {
  text = "";
  write(text: string): void {
    this.text += text;
  }
}

/** One finished run: its exit code, its two streams, and the directory it wrote into. */
interface Analyzed {
  readonly code: number;
  readonly out: string;
  readonly err: string;
  readonly dir: string;
}

/**
 * The platform, invoked from `invoked` and reporting a fixed version, so a report names its
 * target and its analyzer the same way on every machine and at every release.
 */
function hostAt(invoked: string): Host {
  return { ...nodeHost(), workingDirectory: () => invoked, analyzerVersion: () => "0.0.0" };
}

/** A directory of this test's own for the documents a run writes, removed afterwards. */
function outputDir(): string {
  const dir = mkdtempSync(join(tmpdir(), "deadset-ts-analyze-"));
  onTestFinished(() => {
    rmSync(dir, { recursive: true, force: true });
  });
  return dir;
}

/** Runs `analyze` from `invoked` over the target, writing into a fresh directory. */
function analyze(target: string, args: readonly string[] = [], invoked: string = ROOT): Analyzed {
  const dir = outputDir();
  const out = new MemoryWriter();
  const err = new MemoryWriter();
  const code = run(
    ["analyze", `--target=${target}`, `--report=${join(dir, "report.json")}`, ...args],
    out,
    err,
    hostAt(invoked),
  );
  return { code, out: out.text, err: err.text, dir };
}

function reportOf(run: Analyzed): Record<string, unknown> {
  return JSON.parse(readFileSync(join(run.dir, "report.json"), "utf8")) as Record<string, unknown>;
}

function textOf(run: Analyzed): string {
  return readFileSync(join(run.dir, "report.json.txt"), "utf8");
}

function totalsOf(run: Analyzed): Record<string, number> {
  return reportOf(run)["totals"] as Record<string, number>;
}

function findingsOf(run: Analyzed): readonly Record<string, unknown>[] {
  return reportOf(run)["findings"] as Record<string, unknown>[];
}

/** A project of this test's own, removed afterwards. */
function project(files: Readonly<Record<string, string>>): string {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  return root;
}

/** An application whose one entry file uses the one declaration it imports, so nothing in it is dead. */
const CLEAN_APPLICATION = {
  "deadset.json":
    '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
  "package.json": '{ "name": "@example/clean", "private": true, "type": "module" }\n',
  "src/main.ts": 'import { helper } from "./internal.js";\n\nconsole.log(helper());\n',
  "src/internal.ts": "export function helper(): number {\n  return 1;\n}\n",
};

describe("analyze over a fixture", () => {
  it.each([
    "unused-declarations",
    "interfaces",
    "reads-and-writes",
    "non-code-artifacts-imports",
    "suppressions",
    "edge-evaluation",
  ])(
    "writes %s's report and its text rendering",
    async (name) => {
      const got = analyze(fixture("projects", name), ["--format=text"]);

      expect(validate(reportOf(got))).toEqual([]);
      await expect(readFileSync(join(got.dir, "report.json"), "utf8")).toMatchFileSnapshot(
        fixture("golden", `${name}.report.json`),
      );
      await expect(textOf(got)).toMatchFileSnapshot(fixture("golden", `${name}.report.txt`));
    },
    LOAD_TIMEOUT,
  );

  it(
    "renders every finding and stale suppression as a line the published expression matches",
    () => {
      const got = analyze(fixture("projects", "suppressions"), ["--format=text"]);
      const totals = totalsOf(got);
      const lines = textOf(got).split("\n");

      expect(lines.filter((line) => LINE.test(line))).toHaveLength(
        (totals["findings"] ?? 0) + (totals["stale_suppressions"] ?? 0),
      );
      expect(lines.filter((line) => line !== "" && !LINE.test(line))).toEqual([
        expect.stringMatching(/^summary: /u),
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "writes nothing to the output stream, and nothing beside the documents it was asked for",
    () => {
      const got = analyze(fixture("projects", "unused-declarations"), [
        "--format=text",
        "--format=json",
      ]);

      expect(got.out).toBe("");
      expect(readdirSync(got.dir).sort()).toEqual([
        "report.json",
        "report.json.json",
        "report.json.txt",
      ]);
      expect(readFileSync(join(got.dir, "report.json.json"), "utf8")).toBe(
        readFileSync(join(got.dir, "report.json"), "utf8"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "names its target relative to the directory it was invoked from",
    () => {
      const target = fixture("projects", "unused-declarations");

      expect(reportOf(analyze(target))["target"]).toMatchObject({
        root: "fixtures/projects/unused-declarations",
      });
      expect(reportOf(analyze(target, [], target))["target"]).toMatchObject({ root: "." });
    },
    LOAD_TIMEOUT,
  );

  it.each([
    { go: "application", ts: "library" },
    { go: "library", ts: "application" },
  ])(
    "writes the kind a per-language target kind gives TypeScript, %j, as its one kind",
    (kind) => {
      const root = project({
        ...CLEAN_APPLICATION,
        "deadset.json": `${JSON.stringify({ target: { kind }, ts: { entry_files: ["src/main.ts"] } })}\n`,
      });
      const got = reportOf(analyze(root, [], tmpdir()));

      expect(validate(got)).toEqual([]);
      expect(got["target"]).toMatchObject({ kind: kind.ts });
    },
    LOAD_TIMEOUT,
  );
});

describe("the order and the cap", () => {
  it(
    "orders by size when the configuration asks, the largest deletion first",
    () => {
      const sized = findingsOf(
        analyze(fixture("projects", "unused-declarations"), ["--sort=size"]),
      );
      const lines = sized.map(
        (one) => (one["component"] as Record<string, number>)["deletable_lines"] ?? 0,
      );

      expect(lines).toEqual([...lines].sort((a, b) => b - a));
      expect(lines[0]).toBeGreaterThan(lines.at(-1) ?? 0);
    },
    LOAD_TIMEOUT,
  );

  it(
    "keeps the first findings under --max-findings and counts the rest, so printed plus omitted is the total",
    () => {
      const whole = analyze(fixture("projects", "unused-declarations"));
      const capped = analyze(fixture("projects", "unused-declarations"), [
        "--max-findings=3",
        "--format=text",
      ]);

      expect(findingsOf(capped)).toEqual(findingsOf(whole).slice(0, 3));
      expect(totalsOf(capped)).toEqual({
        ...totalsOf(whole),
        omitted: (totalsOf(whole)["findings"] ?? 0) - 3,
      });
      expect(
        textOf(capped)
          .split("\n")
          .filter((line) => LINE.test(line)),
      ).toHaveLength(3);
    },
    LOAD_TIMEOUT,
  );
});

/** The compiler's error for the configuration that names no input, spelled below the target. */
const NO_INPUTS =
  "TS18003: No inputs were found in config file 'tools/tsconfig.json'. Specified 'include' paths were '[\"none/*.ts\"]' and 'exclude' paths were '[]'.";

/** The clean application beside a configuration whose include pattern names no file. */
const WITH_EMPTY_PROJECT = {
  ...CLEAN_APPLICATION,
  "tools/tsconfig.json": '{ "compilerOptions": { "strict": true }, "include": ["none/*.ts"] }\n',
};

/** The setup failure a configuration under `tools/` meets, which imports a file nothing generated. */
const MISSING_MODULE =
  'setup failure: missing-module: tools/gen.ts:1: tools/gen.ts imports "./generated.js", which names no file of the target: run the generator or the build that writes it';

/** The clean application, compiled from `src/` alone, beside a configuration that meets it. */
const WITH_UNGENERATED_PROJECT = {
  ...CLEAN_APPLICATION,
  "tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"src/**/*.ts"'),
  "tools/tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"*.ts"'),
  "tools/gen.ts": 'export { made } from "./generated.js";\n',
};

describe("a configuration that meets a setup failure", () => {
  it(
    "is dropped and named in the report with the failure's line where discovery derived it",
    () => {
      const got = analyze(project(WITH_UNGENERATED_PROJECT), [], tmpdir());
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(report["configurations"]).toEqual([{ id: "tsconfig.json", project: "tsconfig.json" }]);
      expect(report["configurations_not_built"]).toEqual([
        { id: "tools/tsconfig.json", project: "tools/tsconfig.json", error: MISSING_MODULE },
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "ends the run with the failure code and the line where the matrix names it",
    () => {
      const got = analyze(
        project({
          ...WITH_UNGENERATED_PROJECT,
          "deadset.json":
            '{ "target": { "kind": "application" }, "analysis": { "configurations": [{ "id": "app", "project": "tsconfig.json" }, { "id": "tools", "project": "tools/tsconfig.json" }] } }\n',
        }),
        [],
        tmpdir(),
      );

      expect(got.code).toBe(3);
      expect(got.err).toBe(`${MISSING_MODULE}\n`);
      expect(readdirSync(got.dir)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

/**
 * Two configurations reading one manifest whose scripts name a preloaded module as a token, one
 * after `=`, one inside a command substitution, a test file and the entry the tokens root with
 * all it exports, each file holding a declaration nothing uses.
 */
const WITH_SCRIPT_FILES = {
  "deadset.json": '{ "target": { "kind": "application" } }\n',
  "package.json": `${JSON.stringify({
    name: "@example/scripted",
    private: true,
    type: "module",
    scripts: {
      start: "node --require ./src/token.ts --require=./src/setup.ts src/main.ts",
      gen: "V=$(node tools/gen.ts) node src/main.ts",
      test: "mocha --require=./src/__tests__/hooks.ts",
    },
  })}\n`,
  "tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"src/**/*.ts"'),
  "tools/tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"*.ts"'),
  "src/main.ts":
    "export function start(): number {\n  return 1;\n}\nfunction deadInsideMain(): number {\n  return 5;\n}\n",
  "src/token.ts": "export function token(): number {\n  return 2;\n}\n",
  "src/setup.ts": "export function setUp(): number {\n  return 3;\n}\n",
  "src/__tests__/hooks.ts": "export const mochaHooks = { beforeAll(): void {} };\n",
  "tools/gen.ts": "export function gen(): number {\n  return 4;\n}\n",
};

describe("the files a manifest's scripts name", () => {
  it(
    "keep what they export unless a root enters them with all they export, and raise one note for the package and one question per configuration holding one",
    () => {
      const got = analyze(project(WITH_SCRIPT_FILES), ["--exit-code=off"], tmpdir());
      const report = reportOf(got);
      const pathOf = (one: Record<string, unknown>): unknown =>
        (one["position"] as Record<string, unknown>)["path"];

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(
        findingsOf(got).filter((one) =>
          ["src/setup.ts", "tools/gen.ts", "src/__tests__/hooks.ts"].includes(
            pathOf(one) as string,
          ),
        ),
      ).toEqual([]);
      expect(
        findingsOf(got)
          .filter((one) => pathOf(one) === "src/main.ts")
          .map((one) => [one["code"], one["confidence"]]),
      ).toEqual([["DS1002", "certain"]]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([
        {
          kind: "unread-command",
          path: ".",
          message:
            "commands the analysis does not read name src/__tests__/hooks.ts, tools/gen.ts, so no finding is reported about those files themselves or the names they export",
        },
      ]);
      expect(report["unanswered_questions"]).toEqual([
        { configuration: "tools/tsconfig.json", questions: 1, declarations: 2 },
        { configuration: "tsconfig.json", questions: 1, declarations: 2 },
      ]);
    },
    LOAD_TIMEOUT,
  );
});

/**
 * A package whose script names a file by a spelling no token reads, `-r./…`: the file exports
 * one declaration nothing imports, keeps a local live from it, and holds a local nothing
 * references, in TypeScript and in a package-only CommonJS file.
 */
const WITH_HELD_EXPORTS = {
  typescript: {
    "deadset.json": '{ "target": { "kind": "application" } }\n',
    "package.json": `${JSON.stringify({
      name: "@example/held",
      private: true,
      type: "module",
      scripts: { start: "node -r./src/setup.ts src/main.ts" },
    })}\n`,
    "tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"src/**/*.ts"'),
    "src/main.ts": "export function start(): number {\n  return 1;\n}\n",
    "src/setup.ts":
      "const base = 2;\n\nexport function setUp(): number {\n  return base;\n}\n\nfunction deadInsideNamedFile(): number {\n  return 3;\n}\n",
  },
  commonjs: {
    "deadset.json": '{ "target": { "kind": "application" } }\n',
    "package.json": `${JSON.stringify({
      name: "@example/held-cjs",
      private: true,
      scripts: { start: "node -r./setup.cjs main.cjs" },
    })}\n`,
    "main.cjs": 'console.log("main");\n',
    "setup.cjs":
      "const base = 2;\n\nfunction deadInsideNamedFile() {\n  return 3;\n}\n\nmodule.exports.setUp = function setUp() {\n  return base;\n};\n",
  },
} as const;

describe("a file a command names", () => {
  it.each([
    ["typescript", "src/setup.ts"],
    ["commonjs", "setup.cjs"],
  ] as const)(
    "keeps what it exports, in %s, and reports a local nothing references",
    (language, path) => {
      const got = analyze(project(WITH_HELD_EXPORTS[language]), ["--exit-code=off"], tmpdir());
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(
        findingsOf(got)
          .filter((one) => (one["position"] as Record<string, unknown>)["path"] === path)
          .map((one) => [
            one["code"],
            one["confidence"],
            (one["symbol"] as Record<string, unknown>)["name"],
          ]),
      ).toEqual([["DS1002", "certain", "deadInsideNamedFile"]]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([
        {
          kind: "unread-command",
          path: ".",
          // `node -r./x` is no option node reads, so the package's file findings are possible at most.
          message: `commands the analysis does not read name ${path}, so no finding is reported about that file itself or the names it exports; a command runs a file whose path no word of it writes, so a finding that a file of the package is never built or never imported is possible at most`,
        },
      ]);
    },
    LOAD_TIMEOUT,
  );
});

/** A package whose own entry is the one root, and whose `tools` files only commands outside its scripts name. */
const COMMANDED = {
  "deadset.json":
    '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
  "package.json": '{ "name": "@example/commanded", "private": true, "type": "module" }\n',
  "src/main.ts": "export {};\n",
};

/** The tools file `name` exporting one declaration nothing imports. */
function toolFile(name: string): Readonly<Record<string, string>> {
  return { [`tools/${name}.ts`]: `export function ${name}Tool(): number {\n  return 1;\n}\n` };
}

describe("the command strings beside a package's scripts", () => {
  it.each([
    [
      "a workflow step",
      {
        ".github/workflows/ci.yml":
          'on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: node "$PWD/tools/check.ts"\n',
      },
    ],
    ["a git hook", { ".husky/pre-commit": 'node "$PWD/tools/check.ts"\n' }],
  ])(
    "hold the exports of a file %s names",
    (_source, written) => {
      const got = analyze(
        project({ ...COMMANDED, ...toolFile("check"), ...written }),
        ["--exit-code=off"],
        tmpdir(),
      );
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(
        findingsOf(got).filter(
          (one) => (one["position"] as Record<string, unknown>)["path"] === "tools/check.ts",
        ),
      ).toEqual([]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([
        {
          kind: "unread-command",
          path: ".",
          message:
            "commands the analysis does not read name tools/check.ts, so no finding is reported about that file itself or the names it exports",
        },
      ]);
      expect(report["unanswered_questions"]).toEqual([
        { configuration: "tsconfig.json", questions: 1, declarations: 2 },
      ]);
    },
    LOAD_TIMEOUT,
  );

  it.each([
    [
      "a workflow file, in a job's env",
      {
        ".github/workflows/ci.yml":
          'on: push\njobs:\n  verify:\n    runs-on: ubuntu-latest\n    env:\n      SCRIPT: tools/check.ts\n    steps:\n      - run: node "$SCRIPT"\n',
      },
      true,
    ],
    [
      "a pre-commit configuration, in a hook's args",
      {
        ".pre-commit-config.yaml":
          "repos:\n  - repo: local\n    hooks:\n      - id: verify\n        name: verify\n        entry: node\n        language: system\n        args: [tools/check.ts]\n",
      },
      false,
    ],
    [
      "a lefthook file, in a command's env",
      {
        "lefthook.yml":
          'pre-commit:\n  commands:\n    verify:\n      env:\n        SCRIPT: tools/check.ts\n      run: node "$SCRIPT"\n',
      },
      true,
    ],
    [
      "a makefile, in a variable",
      { Makefile: "SCRIPT = tools/check.ts\nverify:\n\tnode $(SCRIPT)\n" },
      true,
    ],
    [
      "nodemon's configuration, in an event command",
      { "nodemon.json": '{ "exec": "node", "events": { "start": "node tools/check.ts" } }\n' },
      false,
    ],
  ])(
    "hold the exports of a file %s names where no command reads it",
    (_source, written, unwritten) => {
      const got = analyze(
        project({ ...COMMANDED, ...toolFile("check"), ...written }),
        ["--exit-code=off"],
        tmpdir(),
      );
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(
        findingsOf(got).filter(
          (one) => (one["position"] as Record<string, unknown>)["path"] === "tools/check.ts",
        ),
      ).toEqual([]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([
        {
          kind: "unread-command",
          path: ".",
          message: [
            "commands the analysis does not read name tools/check.ts, so no finding is reported about that file itself or the names it exports",
            ...(unwritten
              ? [
                  "a command runs a file whose path no word of it writes, so a finding that a file of the package is never built or never imported is possible at most",
                ]
              : []),
          ].join("; "),
        },
      ]);
    },
    LOAD_TIMEOUT,
  );

  it.each([
    ["a husky hook", { ".husky/pre-commit": "#!/bin/sh\n# node tools/check.ts\nnpm test\n" }],
    ["a git hook in .githooks", { ".githooks/pre-push": "# run tools/check.ts first\nexit 0\n" }],
    [
      "a workflow file",
      {
        ".github/workflows/ci.yml":
          "on: push\njobs:\n  verify:\n    runs-on: ubuntu-latest\n    steps:\n      # node tools/check.ts\n      - run: npm test\n",
      },
    ],
  ])(
    "hold nothing a comment of %s names, since a comment is no word",
    (_source, written) => {
      const got = analyze(
        project({ ...COMMANDED, ...toolFile("check"), ...written }),
        ["--exit-code=off"],
        tmpdir(),
      );

      expect(got.code, got.err).toBe(0);
      expect(
        findingsOf(got)
          .filter(
            (one) => (one["position"] as Record<string, unknown>)["path"] === "tools/check.ts",
          )
          .map((one) => one["code"]),
      ).toContain("DS1602");
      expect(
        (reportOf(got)["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "raise one note for the package across its scripts, nodemon's exec, workflow steps, git hooks and makefile recipes",
    () => {
      const got = analyze(
        project({
          ...COMMANDED,
          "package.json": `${JSON.stringify({
            name: "@example/commanded",
            private: true,
            type: "module",
            scripts: { lint: 'node "$PWD/tools/lint.ts"' },
            nodemonConfig: { exec: 'node "$PWD/tools/watch.ts"' },
          })}\n`,
          ...toolFile("lint"),
          ...toolFile("watch"),
          ...toolFile("step"),
          ...toolFile("hook"),
          ...toolFile("recipe"),
          ".github/workflows/ci.yml":
            'on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: node "$PWD/tools/step.ts"\n',
          ".husky/pre-commit": 'node "$PWD/tools/hook.ts"\n',
          Makefile: 'check:\n\tnode "$(CURDIR)/tools/recipe.ts"\n',
        }),
        ["--exit-code=off"],
        tmpdir(),
      );
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(
        findingsOf(got).filter((one) =>
          String((one["position"] as Record<string, unknown>)["path"]).startsWith("tools/"),
        ),
      ).toEqual([]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([
        {
          kind: "unread-command",
          path: ".",
          message:
            "commands the analysis does not read name tools/hook.ts, tools/lint.ts, tools/recipe.ts, tools/step.ts, tools/watch.ts, so no finding is reported about those files themselves or the names they export",
        },
      ]);
      expect(report["unanswered_questions"]).toEqual([
        { configuration: "tsconfig.json", questions: 1, declarations: 10 },
      ]);
    },
    LOAD_TIMEOUT,
  );

  it.each([
    [
      "a workflow step's working-directory",
      {
        ".github/workflows/ci.yml":
          "on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: node .\n        working-directory: tools/publish\n",
      },
    ],
    [
      "a workflow's default working-directory",
      {
        ".github/workflows/ci.yml":
          "on: push\ndefaults:\n  run:\n    working-directory: tools/publish\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: node .\n",
      },
    ],
    [
      "a flow-mapping step's working-directory",
      {
        ".github/workflows/ci.yml":
          "on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - { run: node ., working-directory: tools/publish }\n",
      },
    ],
    [
      "a working-directory an alias names, of a run command an alias names",
      {
        ".github/workflows/ci.yml":
          "on: push\nenv:\n  DIR: &dir tools/publish\n  RUN: &run node .\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - run: *run\n        working-directory: *dir\n",
      },
    ],
    [
      "a working-directory written after a comment-only key line",
      {
        ".github/workflows/ci.yml":
          "on: push\njobs:\n  check:\n    runs-on: ubuntu-latest\n    steps:\n      - working-directory: # the tool\n          tools/publish\n        run: # run it\n          node .\n",
      },
    ],
    [
      "a lefthook command's root",
      {
        "lefthook.yml":
          'pre-commit:\n  commands:\n    check:\n      root: "tools/publish/"\n      run: node .\n',
      },
    ],
  ])(
    "root the index file a command run in %s names by `.`, with no note",
    (_source, written) => {
      const got = analyze(
        project({
          ...COMMANDED,
          "tools/publish/index.ts": "export function publishTool(): number {\n  return 1;\n}\n",
          ...written,
        }),
        ["--exit-code=off"],
        tmpdir(),
      );
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(
        findingsOf(got).filter(
          (one) =>
            (one["position"] as Record<string, unknown>)["path"] === "tools/publish/index.ts",
        ),
      ).toEqual([]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

/** A package with no command string at all, and a file whose whole name is an extension. */
const WITHOUT_COMMANDS = {
  "deadset.json":
    '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
  "package.json": '{ "name": "@example/silent", "private": true, "type": "module" }\n',
  "tsconfig.json": `${JSON.stringify({
    ...(JSON.parse(TSCONFIG) as Record<string, unknown>),
    include: undefined,
    files: ["src/main.ts", "src/.ts"],
  })}\n`,
  "src/main.ts": "export {};\n",
  "src/.ts": "export function dotNamed(): number {\n  return 1;\n}\n",
};

describe("a package with no command strings", () => {
  it(
    "holds none of its files, so a file whose whole name is an extension and its export are reported",
    () => {
      const got = analyze(project(WITHOUT_COMMANDS), ["--exit-code=off"], tmpdir());
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(
        findingsOf(got)
          .filter((one) => (one["position"] as Record<string, unknown>)["path"] === "src/.ts")
          .map((one) => [
            one["code"],
            one["confidence"],
            (one["symbol"] as Record<string, unknown>)["name"],
          ]),
      ).toEqual([
        ["DS1602", "certain", "src/.ts"],
        ["DS1001", "certain", "dotNamed"],
      ]);
      expect(
        (report["notes"] as Record<string, unknown>[]).filter(
          (one) => one["kind"] === "unread-command",
        ),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

describe("a configuration that names no input", () => {
  it(
    "is dropped and named in the report where discovery derived it, and the rest is analyzed",
    () => {
      const got = analyze(project(WITH_EMPTY_PROJECT), [], tmpdir());
      const report = reportOf(got);

      expect(got.code, got.err).toBe(0);
      expect(validate(report)).toEqual([]);
      expect(report["configurations"]).toEqual([{ id: "tsconfig.json", project: "tsconfig.json" }]);
      expect(report["configurations_not_built"]).toEqual([
        {
          id: "tools/tsconfig.json",
          project: "tools/tsconfig.json",
          error: NO_INPUTS,
        },
      ]);
      expect(got.err).toBe(
        `deadset-ts: the derived configuration tools/tsconfig.json was not built and is not analyzed: ${NO_INPUTS}\n`,
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "ends the run with the configuration exit code where the matrix names it",
    () => {
      const got = analyze(
        project({
          ...WITH_EMPTY_PROJECT,
          "deadset.json": JSON.stringify({
            target: { kind: "application" },
            ts: { entry_files: ["src/main.ts"] },
            analysis: {
              configurations: [
                { id: "main", project: "tsconfig.json" },
                { id: "tools", project: "tools/tsconfig.json" },
              ],
            },
          }),
        }),
        [],
        tmpdir(),
      );

      expect(got.code).toBe(3);
      expect(got.err).toContain("TS18003");
    },
    LOAD_TIMEOUT,
  );
});

describe("the exit code", () => {
  it(
    "is 0 for a report holding no finding at or above the failing severity",
    () => {
      const got = analyze(project(CLEAN_APPLICATION), [], tmpdir());

      expect(got.code).toBe(0);
      expect(totalsOf(got)["findings"]).toBe(0);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is 1 for a report holding a finding at the failing severity",
    () => {
      const got = analyze(fixture("projects", "unused-declarations"));

      expect(got.code).toBe(1);
      expect(got.err).toBe("");
    },
    LOAD_TIMEOUT,
  );

  it(
    "is 1 for a report holding a stale suppression, and names the count",
    () => {
      const got = analyze(fixture("projects", "suppressions"));

      expect(got.code).toBe(1);
      expect(got.err).toBe(
        `deadset-ts: ${String(totalsOf(got)["stale_suppressions"])} stale suppressions\n`,
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "is 0 when the failing severity is above every finding's",
    () => {
      const warnOnly = project({
        ...CLEAN_APPLICATION,
        "src/main.ts": 'import { run } from "./internal.js";\n\nconsole.log(run());\n',
        "src/internal.ts":
          "export function helper(): number {\n  return 1;\n}\n\nexport function run(): number {\n  return helper() * 2;\n}\n",
      });
      const got = analyze(warnOnly, [], tmpdir());

      expect(findingsOf(got).map((one) => one["severity"])).toEqual(["warn"]);
      expect(got.code).toBe(0);
    },
    LOAD_TIMEOUT,
  );

  it("is 2 when no report path is named", () => {
    const err = new MemoryWriter();

    expect(
      run(
        ["analyze", `--target=${fixture("projects", "unused-declarations")}`],
        new MemoryWriter(),
        err,
        hostAt(ROOT),
      ),
    ).toBe(2);
    expect(err.text).toContain("--report");
  });

  it.each([
    ["a format this analyzer does not render", "--format=html"],
    ["a format named twice", "--format=text --format=text"],
    ["an exit-code value outside on and off", "--exit-code=maybe"],
  ])("is 2 for %s, and writes no report", (_what, options) => {
    const got = analyze(fixture("projects", "unused-declarations"), options.split(" "));

    expect(got.code).toBe(2);
    expect(readdirSync(got.dir)).toEqual([]);
  });

  it.each([
    ["the stale-suppression code", '"DS9003": "warn"'],
    ["the family that holds it", '"DS90": "allow"'],
  ])("is 2 for a severity key naming %s, and writes no report", (_what, key) => {
    const got = analyze(
      project({
        ...CLEAN_APPLICATION,
        "deadset.json": `{ "target": { "kind": "application" }, "severity": { ${key} } }\n`,
      }),
      [],
      tmpdir(),
    );

    expect(got.code).toBe(2);
    expect(got.err).toContain("severity.DS90");
    expect(readdirSync(got.dir)).toEqual([]);
  });

  it(
    "is 3 for a target that imports a file nothing generated, and writes no report",
    () => {
      const got = analyze(failingToLoad(), [], tmpdir());

      expect(got.code).toBe(3);
      expect(got.err).toMatch(
        /^setup failure: missing-module: src\/broken\.ts:1: src\/broken\.ts imports "\.\/generated\.js"/mu,
      );
      expect(readdirSync(got.dir)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "follows the findings for a target whose own file holds a type error, listing the skip",
    () => {
      const broken = project({
        ...CLEAN_APPLICATION,
        "src/broken.ts": "export const broken: string = 1;\n",
      });
      const got = analyze(broken, [], tmpdir());

      expect(got.code, got.err).toBe(0);
      expect(got.err).toContain("deadset-ts: src/broken.ts:1: ");
      expect(reportOf(got)["type_error_skips"]).toEqual([
        {
          path: "src/broken.ts",
          line: 1,
          message: "Type 'number' is not assignable to type 'string'.",
        },
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reports nothing inside a function a type error skips, a dead local of it included",
    () => {
      const broken = project({
        ...CLEAN_APPLICATION,
        "src/main.ts":
          'import { helper } from "./internal.js";\nimport { broken } from "./broken.js";\n\nconsole.log(helper(), broken(1));\n',
        "src/broken.ts":
          "export function broken(input: number): number {\n  const unusedLocal = 4;\n  const n: string = input;\n  return n.length;\n}\n",
      });
      const got = analyze(broken, [], tmpdir());

      expect(got.code, got.err).toBe(0);
      expect(reportOf(got)["type_error_skips"]).toEqual([
        {
          path: "src/broken.ts",
          line: 3,
          message: "Type 'number' is not assignable to type 'string'.",
        },
      ]);
      expect(findingsOf(got)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is 3 for a target outside the directory the run was invoked from, which no report can name",
    () => {
      const got = analyze(project(CLEAN_APPLICATION));

      expect(got.code).toBe(3);
      expect(got.err).toMatch(
        /^run failure: unreportable-path: a report names its target relative to the directory the run was invoked from, .*: run from a directory that does\n$/u,
      );
      expect(readdirSync(got.dir)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is 4 for a report holding a pending finding, which outranks the findings it also holds",
    () => {
      const got = analyze(fixture("projects", "visibility-narrowing"));

      expect(got.code).toBe(4);
      expect(totalsOf(got)["findings"]).toBeGreaterThan(0);
      expect(got.err).toBe(
        "deadset-ts: 2 pending findings: the report names a declared cross-language edge, and no merge has resolved it\n",
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "is 0 under --exit-code=off, which names the verdict and still writes the report",
    () => {
      const got = analyze(fixture("projects", "unused-declarations"), ["--exit-code=off"]);

      expect(got.code).toBe(0);
      expect(got.err).toBe(
        "deadset-ts: the exit code is configured off: the verdict of this run is 1\n",
      );
      expect(validate(reportOf(got))).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

describe("the baseline", () => {
  it(
    "records every finding, the omitted ones included, and each one reading them back exposes, so the next run reports none",
    () => {
      const tree = mkdtempSync(join(tmpdir(), "deadset-ts-baseline-"));
      onTestFinished(() => {
        rmSync(tree, { recursive: true, force: true });
      });
      cpSync(fixture("projects", "unused-declarations"), tree, { recursive: true });
      const baseline = join(tree, "deadset-baseline.json");

      const first = analyze(tree, ["--max-findings=1", `--baseline-write=${baseline}`], tree);
      const rows = (JSON.parse(readFileSync(baseline, "utf8")) as { baseline: unknown[] }).baseline;
      const second = analyze(tree, [], tree);

      expect(findingsOf(first)).toHaveLength(1);
      expect(totalsOf(first)["findings"]).toBe(28);
      expect(rows).toHaveLength(33);
      expect(totalsOf(second)).toMatchObject({
        findings: 0,
        stale_suppressions: 0,
        suppressions_in_effect: 33,
        reasons_recorded: 33,
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "records a finding in a .vue or a .svelte component file under its reference, which the next run reads back",
    () => {
      const tree = mkdtempSync(join(tmpdir(), "deadset-ts-baseline-"));
      onTestFinished(() => {
        rmSync(tree, { recursive: true, force: true });
      });
      cpSync(fixture("corpus", "findings-in-component-files", "ts", "target"), tree, {
        recursive: true,
      });
      // Isolates the baseline from the serializer class, which the components' logging opens.
      writeFileSync(
        join(tree, "deadset.json"),
        '{ "target": { "kind": "application" }, "exemptions": { "disabled": ["serialization-contract"] } }\n',
      );
      const baseline = join(tree, "deadset-baseline.json");

      const first = analyze(tree, [`--baseline-write=${baseline}`], tree);
      const rows = (
        JSON.parse(readFileSync(baseline, "utf8")) as { baseline: { symbol: string }[] }
      ).baseline;
      const second = analyze(tree, [], tree);

      expect(first.code).toBe(1);
      expect(rows.map((row) => row.symbol)).toEqual([
        "ts://@example/target/src/Card.svelte#Tile.hidden",
        "ts://@example/target/src/Panel.vue#Row.dead",
      ]);
      expect(second.code).toBe(0);
      expect(totalsOf(second)).toMatchObject({
        findings: 0,
        stale_suppressions: 0,
        suppressions_in_effect: 2,
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "keeps the Go analyzer's rows of the baseline it rewrites, before its own",
    () => {
      const tree = mkdtempSync(join(tmpdir(), "deadset-ts-baseline-"));
      onTestFinished(() => {
        rmSync(tree, { recursive: true, force: true });
      });
      cpSync(fixture("projects", "unused-declarations"), tree, { recursive: true });
      const baseline = join(tree, "deadset-baseline.json");
      const goRow = {
        code: "DS1001",
        symbol: "go://example.com/app#Unused",
        path: "app.go",
        reason: "recorded by deadset-go 1.0.0",
      };
      writeFileSync(baseline, JSON.stringify({ baseline: [goRow] }));

      analyze(tree, [`--baseline-write=${baseline}`], tree);
      const rows = (JSON.parse(readFileSync(baseline, "utf8")) as { baseline: unknown[] }).baseline;

      expect(rows[0]).toEqual(goRow);
      expect(rows).toHaveLength(34);
    },
    LOAD_TIMEOUT,
  );

  it(
    "refuses with exit code 3 to rewrite a baseline whose other language's row it cannot read, and leaves it as it was",
    () => {
      const tree = mkdtempSync(join(tmpdir(), "deadset-ts-baseline-"));
      onTestFinished(() => {
        rmSync(tree, { recursive: true, force: true });
      });
      cpSync(fixture("projects", "unused-declarations"), tree, { recursive: true });
      const baseline = join(tree, "deadset-baseline.json");
      const held = `${JSON.stringify({ baseline: [{ code: "DS1001", symbol: "go://example.com/app#Unused", line: 3 }] })}\n`;
      writeFileSync(baseline, held);

      const got = analyze(tree, [`--baseline-write=${baseline}`], tree);

      expect(got.code).toBe(3);
      expect(got.err).toMatch(
        new RegExp(
          `^run failure: unwritten-output: ${baseline}: baseline deadset-baseline\\.json:1:\\d+: the member "line" is not one the grammar declares: .*: name a path the run can write, or repair the rows of the baseline the run would keep\n$`,
          "u",
        ),
      );
      expect(readFileSync(baseline, "utf8")).toBe(held);
    },
    LOAD_TIMEOUT,
  );

  it.each([
    ["at the target root", true],
    ["outside the target", false],
  ])(
    "refuses with the usage code a baseline write over a document past the Contract's bound %s, read one byte past it, and leaves it as it was",
    (_, inTarget) => {
      const tree = mkdtempSync(join(tmpdir(), "deadset-ts-baseline-"));
      const beside = outputDir();
      onTestFinished(() => {
        rmSync(tree, { recursive: true, force: true });
      });
      cpSync(fixture("projects", "unused-declarations"), tree, { recursive: true });
      const baseline = join(inTarget ? tree : beside, "deadset-baseline.json");
      const held = '{"baseline": []}'.padEnd((16 << 20) + 1);
      writeFileSync(baseline, held);
      const limits: (number | undefined)[] = [];
      const host: Host = {
        ...hostAt(tree),
        readFile: (path, limit) => {
          if (path === baseline) {
            limits.push(limit);
          }
          return nodeHost().readFile(path, limit);
        },
      };
      const err = new MemoryWriter();

      const code = run(
        [
          "analyze",
          `--target=${tree}`,
          `--report=${join(beside, "report.json")}`,
          `--baseline-write=${baseline}`,
        ],
        new MemoryWriter(),
        err,
        host,
      );

      expect(code, err.text).toBe(2);
      expect(err.text).toContain(`${baseline}: holds more than ${String(16 << 20)} bytes`);
      expect(limits).toEqual([(16 << 20) + 1]);
      expect(readFileSync(baseline, "utf8")).toBe(held);
    },
    LOAD_TIMEOUT,
  );

  it(
    "leaves an existing baseline untouched when the run fails",
    () => {
      const tree = failingToLoad();
      const baseline = join(tree, "deadset-baseline.json");
      writeFileSync(baseline, "kept\n");

      expect(analyze(tree, [`--baseline-write=${baseline}`], tmpdir()).code).toBe(3);
      expect(readFileSync(baseline, "utf8")).toBe("kept\n");
    },
    LOAD_TIMEOUT,
  );
});

/** An application whose library holds two dead exports, the first adjudicated by an inline directive. */
function adjudicated(directive: boolean): string {
  return project({
    ...CLEAN_APPLICATION,
    "src/internal.ts": `export function helper(): number {\n  return 1;\n}\n\n${directive ? "// deadset:ignore DS1001 -- kept for a plugin that loads it by name\n" : ""}export function kept(): number {\n  return 2;\n}\n\nexport function dropped(): number {\n  return 3;\n}\n`,
  });
}

/** A target whose analysis fails with 3, so a refusal with 2 is one that came before it. */
function failingToLoad(): string {
  return project({
    ...CLEAN_APPLICATION,
    "src/broken.ts": 'export { made } from "./generated.js";\n',
  });
}

interface SarifRun {
  readonly results: readonly {
    readonly ruleId: string;
    readonly locations: readonly {
      readonly physicalLocation: { readonly region: { readonly startLine: number } };
    }[];
  }[];
  readonly properties: { readonly totals: Record<string, number> };
}

function sarifRunOf(got: Analyzed): SarifRun {
  const log = JSON.parse(readFileSync(join(got.dir, "report.json.sarif"), "utf8")) as {
    runs: SarifRun[];
  };
  const [only] = log.runs;
  if (only === undefined || log.runs.length !== 1) {
    throw new Error(`the SARIF log holds ${String(log.runs.length)} runs`);
  }
  return only;
}

describe("the renderings beside the report", () => {
  it(
    "omits a suppressed finding from the SARIF document while its totals count the suppression",
    () => {
      const open = analyze(adjudicated(false), ["--format=sarif"], tmpdir());
      const kept = analyze(adjudicated(true), ["--format=sarif"], tmpdir());
      const lines = (run: SarifRun): readonly number[] =>
        run.results.map((one) => one.locations[0]?.physicalLocation.region.startLine ?? 0);

      expect(lines(sarifRunOf(open))).toEqual([5, 9]);
      expect(lines(sarifRunOf(kept))).toEqual([10]);
      expect(totalsOf(kept)).toMatchObject({ findings: 1, suppressions_in_effect: 1 });
      expect(sarifRunOf(kept).properties.totals).toEqual(totalsOf(kept));
    },
    LOAD_TIMEOUT,
  );

  it(
    "writes every format beside the report at its suffix, one record per finding and stale suppression in each",
    () => {
      const dir = outputDir();
      const template = join(dir, "codes.tmpl");
      writeFileSync(
        template,
        "{{range .findings}}{{.code}}\n{{end}}{{range .stale_suppressions}}{{.code}}\n{{end}}",
      );
      const got = analyze(fixture("projects", "suppressions"), [
        "--format=text",
        "--format=github",
        "--format=sarif",
        "--format=template",
        `--template=${template}`,
      ]);
      const records = (totalsOf(got)["findings"] ?? 0) + (totalsOf(got)["stale_suppressions"] ?? 0);
      const rendered = (suffix: string): string =>
        readFileSync(join(got.dir, `report.json${suffix}`), "utf8");

      expect(readdirSync(got.dir).sort()).toEqual([
        "report.json",
        "report.json.annotations",
        "report.json.sarif",
        "report.json.tmpl",
        "report.json.txt",
      ]);
      expect(
        rendered(".annotations")
          .split("\n")
          .filter((line) => line.startsWith("::")),
      ).toHaveLength(records);
      expect(sarifRunOf(got).results).toHaveLength(records);
      expect(
        rendered(".tmpl")
          .split("\n")
          .filter((line) => line !== ""),
      ).toEqual(sarifRunOf(got).results.map((one) => one.ruleId));
    },
    LOAD_TIMEOUT,
  );

  it(
    "annotates a warn finding as a warning, whatever the failing severity",
    () => {
      const warnOnly = project({
        ...CLEAN_APPLICATION,
        "src/main.ts": 'import { run } from "./internal.js";\n\nconsole.log(run());\n',
        "src/internal.ts":
          "export function helper(): number {\n  return 1;\n}\n\nexport function run(): number {\n  return helper() * 2;\n}\n",
      });
      const level = (options: readonly string[]): string =>
        readFileSync(
          join(
            analyze(warnOnly, ["--format=github", ...options], tmpdir()).dir,
            "report.json.annotations",
          ),
          "utf8",
        ).split(" ", 1)[0] ?? "";

      expect(level([])).toBe("::warning");
      expect(level(["--fail-on=warn"])).toBe("::warning");
    },
    LOAD_TIMEOUT,
  );

  it.each([
    ["a template that does not parse", "{{if .findings}}never closed"],
    ["a template naming a function it does not define", "{{upper .schema_version}}"],
  ])("is 2 for %s, before any analysis and with no report written", (_what, source) => {
    const dir = outputDir();
    const template = join(dir, "broken.tmpl");
    writeFileSync(template, source);
    const got = analyze(failingToLoad(), ["--format=template", `--template=${template}`], tmpdir());

    expect(got.code).toBe(2);
    expect(got.err).toContain(`--template=${template}: line 1: `);
    expect(readdirSync(got.dir)).toEqual([]);
  });

  it.each([
    ["the template format with no template named", ["--format=template"]],
    ["a template file that cannot be read", ["--template=/nonexistent/x.tmpl"]],
  ])("is 2 for %s, before any analysis and with no report written", (_what, options) => {
    const got = analyze(failingToLoad(), options, tmpdir());

    expect(got.code).toBe(2);
    expect(readdirSync(got.dir)).toEqual([]);
  });

  it(
    "is 3 for a template naming a member the report does not carry, and writes no rendering of it",
    () => {
      const dir = outputDir();
      const template = join(dir, "missing.tmpl");
      writeFileSync(template, "{{.totals.nothing_here}}");
      const got = analyze(fixture("projects", "unused-declarations"), [
        "--format=template",
        `--template=${template}`,
      ]);

      expect(got.code).toBe(3);
      expect(got.err).toBe(
        `run failure: unwritten-output: ${join(got.dir, "report.json")}.tmpl: the document has no member "nothing_here" here: name a path the run can write, or correct the template that renders it\n`,
      );
      expect(readdirSync(got.dir)).toEqual(["report.json"]);
    },
    LOAD_TIMEOUT,
  );
});

describe("a configured declaration", () => {
  it(
    "that names no declaration in any project is reported once per entry, in each shape and under each key, and one that names a declaration is not",
    () => {
      const root = project({
        "deadset.json": `${JSON.stringify({
          target: { kind: "application" },
          ts: {
            entry_files: ["src/main.ts"],
            injection_registrations: [{ global: "neverDeclared.register" }],
            serializers: [
              { symbol: "ts://@example/configured/src/main.ts#encode" },
              { module: "@example/absent", name: "encode" },
            ],
            lifecycle_contracts: [
              {
                components: [{ symbol: "ts://@example/configured/src/main.ts#missing" }],
                bases: [{ global: "JSON.parse" }],
                members: ["attach"],
              },
            ],
          },
        })}\n`,
        "package.json": '{ "name": "@example/configured", "private": true, "type": "module" }\n',
        "src/main.ts":
          "export function encode(value: unknown): string {\n  return String(value);\n}\n\nconsole.log(encode(1));\n",
      });
      const got = analyze(root, [], root);
      expect(got.err).toBe("");
      const unmatched = findingsOf(got)
        .filter((one) => one["code"] === "DS9006")
        .map((one) => ({
          ref: (one["symbol"] as Record<string, unknown>)["ref"],
          kind: (one["symbol"] as Record<string, unknown>)["kind"],
          path: (one["position"] as Record<string, unknown>)["path"],
          severity: one["severity"],
          relation: one["liveness_relation"],
        }));

      expect(got.code).toBe(1);
      expect(unmatched).toEqual(
        [
          "#neverDeclared.register",
          "@example/absent#encode",
          "ts://@example/configured/src/main.ts#missing",
        ].map((ref) => ({
          ref,
          kind: "configured-declaration",
          path: "deadset.json",
          severity: "deny",
          relation: undefined,
        })),
      );
    },
    LOAD_TIMEOUT,
  );
});

describe("an unused parameter", () => {
  it(
    "is reported in a project whose compiler configuration does not set noUnusedParameters, and the run does not fail",
    () => {
      const root = project({
        "deadset.json":
          '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
        "package.json": '{ "name": "@example/parameter", "private": true, "type": "module" }\n',
        "src/main.ts":
          "function scaled(value: number, factor: number): number {\n  return value * 2;\n}\n\nconsole.log(scaled(1, 2));\n",
      });
      const got = analyze(root, [], root);

      expect(got.code).toBe(0);
      expect(
        findingsOf(got).map((one) => [
          one["code"],
          (one["symbol"] as Record<string, unknown>)["name"],
          one["severity"],
        ]),
      ).toEqual([["DS1401", "factor", "warn"]]);
    },
    LOAD_TIMEOUT,
  );
});

describe("a question the checker does not answer", () => {
  it(
    "is counted on the error stream under its configuration's path below the target",
    () => {
      const target = fixture("projects", "published-exports");
      const failing = (options: EngineOptions): Engine => {
        const engine = openEngine(options);
        return {
          ...engine,
          ask: (accessor, locations, question) => {
            if (
              accessor === "getExportsOfModule" &&
              locations().some((at) => at.endsWith('/src/index"'))
            ) {
              throw new Error("panic: runtime error: invalid memory address");
            }
            return engine.ask(accessor, locations, question);
          },
        };
      };
      const dir = outputDir();
      const err = new MemoryWriter();

      run(
        ["analyze", `--target=${target}`, `--report=${join(dir, "report.json")}`],
        new MemoryWriter(),
        err,
        hostAt(ROOT),
        failing,
      );

      expect(err.text).toContain(
        "the checker answered 1 question with a failure (tsconfig.json: 1)",
      );
    },
    LOAD_TIMEOUT,
  );
});

describe("analyze --facts", () => {
  const GENERATED = {
    ...CLEAN_APPLICATION,
    "src/main.ts":
      'import { helper } from "./internal.js";\nimport { message } from "./gen/v1/a_pb.js";\n\nconsole.log(helper(), message);\n',
    "src/gen/v1/a_pb.ts":
      '// @generated by protoc-gen-es v2.16.0 with parameter "target=ts"\n// @generated from file v1/a.proto (package v1, syntax proto3)\n\nexport const message = 1;\n\nexport const unused = 2;\n',
    "src/notice.ts":
      "// Bundle constants.\n// This file is generated by the bundler;\n// do not edit it by hand.\nexport const notice = 1;\n",
  };

  it(
    "writes the facts document after the report, and the report is the same with and without it",
    () => {
      const target = project(GENERATED);
      const plain = analyze(target, [], target);
      const facts = analyze(target, [`--facts=${join(outputDir(), "facts.json")}`], target);
      expect(facts.err).toBe("");
      expect(facts.code).toBe(plain.code);
      expect(readFileSync(join(facts.dir, "report.json"), "utf8")).toBe(
        readFileSync(join(plain.dir, "report.json"), "utf8"),
      );
      expect(readdirSync(facts.dir)).toEqual(readdirSync(plain.dir));
    },
    LOAD_TIMEOUT,
  );

  it(
    "lists each generated file with the evidence, line and text that decided it, and the generator row it matches",
    () => {
      const target = project(GENERATED);
      const dir = outputDir();
      const path = join(dir, "facts.json");
      const ran = analyze(target, [`--facts=${path}`], target);
      const document = JSON.parse(readFileSync(path, "utf8")) as unknown;

      expect(ran.err).toBe("");
      expect(validateFacts(document)).toEqual([]);
      expect(document).toEqual({
        facts_version: "1.0.0",
        analyzer: { name: "deadset-ts", version: "0.0.0" },
        language: "ts",
        evaluated: true,
        generated: [
          {
            path: "src/gen/v1/a_pb.ts",
            line: 1,
            evidence: "tag",
            detail: '// @generated by protoc-gen-es v2.16.0 with parameter "target=ts"',
            generator: { row: "protoc-gen-es-2", version: "v2.16.0" },
            schema_files: ["v1/a.proto"],
          },
          {
            path: "src/notice.ts",
            line: 2,
            evidence: "notice",
            detail: "// This file is generated by the bundler;",
          },
        ],
        bindings: [],
      });
    },
    LOAD_TIMEOUT,
  );

  it("refuses an empty path", () => {
    const ran = analyze(project(CLEAN_APPLICATION), ["--facts="]);

    expect(ran.code).toBe(2);
    expect(ran.err).toContain("--facts names the path the facts document is written to");
  });
});

/**
 * A target holding the files given beside a tsconfig and a manifest, analyzed at every
 * confidence: an application entered at src/main.ts, or a library publishing it.
 */
function unsafeTarget(
  kind: "application" | "library",
  files: Readonly<Record<string, string>>,
): string {
  return project({
    "tsconfig.json": TSCONFIG,
    "package.json": `${JSON.stringify({
      name: "@example/unsafe",
      type: "module",
      ...(kind === "library" ? { exports: "./src/main.ts" } : { private: true }),
    })}\n`,
    "deadset.json": `${JSON.stringify({
      target: { kind },
      analysis: { min_confidence: "possible" },
      ...(kind === "application" ? { ts: { entry_files: ["src/main.ts"] } } : {}),
      // Isolates the key spelling from the serializer class's open retention.
      exemptions: { disabled: ["serialization-contract"] },
    })}\n`,
    ...files,
  });
}

/**
 * Every location of a report the report schema holds a path at: a value of
 * finding.schema.json's relative_path, or one whose pattern refuses the control
 * characters a path refuses. A location is the member names leading to it, joined by
 * dots, with [] after an array.
 */
function schemaPathLocations(): readonly string[] {
  const documents: Readonly<Record<string, Record<string, unknown>>> = {
    "report.schema.json": contractDocument("report.schema.json"),
    "finding.schema.json": contractDocument("finding.schema.json"),
  };
  const found = new Set<string>();
  const open = new Set<string>();
  const resolved = (file: string, pointer: string): unknown =>
    pointer === ""
      ? documents[file]
      : pointer
          .slice(1)
          .split("/")
          .reduce<unknown>(
            (node, part) => (node as Record<string, unknown>)[part],
            documents[file],
          );
  const walk = (file: string, node: unknown, at: string): void => {
    if (typeof node !== "object" || node === null) {
      return;
    }
    const object = node as Record<string, unknown>;
    const ref = object["$ref"];
    if (typeof ref === "string") {
      const [named = "", pointer = ""] = ref.split("#");
      const target = named === "" ? file : named;
      if (pointer === "/$defs/relative_path") {
        found.add(at);
        return;
      }
      const key = `${target}#${pointer}`;
      if (!open.has(key)) {
        open.add(key);
        walk(target, resolved(target, pointer), at);
        open.delete(key);
      }
    }
    const pattern = object["pattern"];
    if (typeof pattern === "string" && pattern.includes(String.raw`\x00-\x1f\x7f`)) {
      found.add(at);
    }
    for (const [name, property] of Object.entries(
      (object["properties"] ?? {}) as Record<string, unknown>,
    )) {
      walk(file, property, at === "" ? name : `${at}.${name}`);
    }
    walk(file, object["items"], `${at}[]`);
    for (const keyword of ["allOf", "anyOf", "oneOf"]) {
      for (const branch of (object[keyword] ?? []) as unknown[]) {
        walk(file, branch, at);
      }
    }
    walk(file, object["then"], at);
    walk(file, object["else"], at);
  };
  walk("report.schema.json", documents["report.schema.json"], "");
  return [...found].sort();
}

/** Every string `document` holds at `location`, spelled as `schemaPathLocations` spells one. */
function valuesAt(document: unknown, location: string): readonly string[] {
  let nodes: unknown[] = [document];
  for (const part of location.split(".")) {
    const name = part.endsWith("[]") ? part.slice(0, -2) : part;
    nodes = nodes.flatMap((node) => {
      const value =
        typeof node === "object" && node !== null
          ? (node as Record<string, unknown>)[name]
          : undefined;
      if (value === undefined) {
        return [];
      }
      return part.endsWith("[]") ? ((value as unknown[] | undefined) ?? []) : [value];
    });
  }
  return nodes.filter((node): node is string => typeof node === "string");
}

/**
 * The path locations the fixture below fills, those of them it fills with the file whose
 * name holds the class's character, and every other location the report schema holds. A
 * location the schema gains fails the test until it is listed.
 */
const FILLED_PATHS = [
  "target.root",
  "findings[].position.path",
  "findings[].details.write_positions[].path",
  "findings[].details.implementations[].position.path",
  "components[].members[].position.path",
  "stale_suppressions[].position.path",
  "stale_suppressions[].entry.path",
];
const NAMING_THE_FILE = [
  "findings[].position.path",
  "findings[].details.write_positions[].path",
  "findings[].details.implementations[].position.path",
  "components[].members[].position.path",
];
const UNFILLED_PATHS = [
  "findings[].details.name_literal.path",
  "findings[].details.entry.path",
  "edge_evaluations[].finding.position.path",
  "edge_evaluations[].finding.details.write_positions[].path",
  "edge_evaluations[].finding.details.implementations[].position.path",
  "edge_evaluations[].finding.details.name_literal.path",
  "edge_evaluations[].finding.details.entry.path",
  "configurations[].project",
  "configurations_not_built[].project",
  "excluded_by_cgo[]",
  "type_error_skips[].path",
  "notes[].path",
  "conventions_applied[].manifest",
];

/**
 * One file name per class of character a reference spells apart: a C0 control, a C1
 * control, a bidirectional control, the line separator, a space, % and #. A report path
 * holds each as the file name does, and the report's path form refuses only a C0 control
 * or DEL, so a run whose report would name such a file ends with the run failure
 * product-fault.
 */
const PATH_CLASSES = [
  { label: "c0-control", name: "src/w\u001bx.ts", faults: true },
  { label: "c1-control", name: "src/w\u009bx.ts", faults: false },
  { label: "bidi-control", name: "src/w\u202ex.ts", faults: false },
  { label: "line-separator", name: "src/w\u2028x.ts", faults: false },
  { label: "space", name: "src/w x.ts", faults: false },
  { label: "percent", name: "src/w%x.ts", faults: false },
  { label: "number-sign", name: "src/w#x.ts", faults: false },
];

/**
 * The findings of the fixture below, as `findingSummary` writes each, with `%s` standing
 * for the file whose name holds the class's character.
 */
const PATH_CLASS_FINDINGS = [
  "DS1002 dead src/main.ts:3",
  "DS1602 src/shape.ts src/shape.ts:1",
  "DS1201 Unused src/shape.ts:1 implementations=[%s:5]",
  "DS1503 Box src/state.ts:1",
  "DS1301 Box.count src/state.ts:2 writes=[%s:3]",
  "DS1301 Box.shared src/state.ts:3 writes=[src/main.ts:2 %s:4]",
  "DS1001 Other %s:5",
  "DS1001 hidden %s:8",
];

/** A position as the report writes it, by the members a summary reads. */
interface At {
  readonly path: string;
  readonly line: number;
}

/**
 * A finding's code, name and position, then the paths and lines of the nested positions
 * it carries, which two runs over one tree agree on whatever spelling their references take.
 */
function findingSummary(finding: Record<string, unknown>): string {
  const at = (position: At): string => `${position.path}:${String(position.line)}`;
  const details = finding["details"] as {
    implementations?: { position: At }[];
    name_literal?: At;
    write_positions?: At[];
  };
  return [
    `${String(finding["code"])} ${(finding["symbol"] as { name: string }).name} ${at(finding["position"] as At)}`,
    ...(details.implementations === undefined || details.implementations.length === 0
      ? []
      : [`implementations=[${details.implementations.map((one) => at(one.position)).join(" ")}]`]),
    ...(details.name_literal === undefined ? [] : [`name_literal=${at(details.name_literal)}`]),
    ...(details.write_positions === undefined || details.write_positions.length === 0
      ? []
      : [`writes=[${details.write_positions.map(at).join(" ")}]`]),
  ].join(" ");
}

describe("a file name of every class a reference spells apart", () => {
  it("is listed at every location the report schema holds a path", () => {
    expect([...schemaPathLocations()]).toEqual([...FILLED_PATHS, ...UNFILLED_PATHS].sort());
  });

  it.each(PATH_CLASSES)(
    "is analyzed, and the report names it as the file system does ($label)",
    ({ name, faults }) => {
      const module = `./${name.slice("src/".length, -".ts".length)}.js`;
      // Isolates the path spelling from the serializer class's open retention.
      const root = project(
        isolatedFiles({
          "tsconfig.json": TSCONFIG,
          "package.json": `${JSON.stringify({ name: "@example/paths", private: true, type: "module" })}\n`,
          "deadset.json": `${JSON.stringify({
            target: { kind: "application" },
            analysis: { min_confidence: "possible" },
            ts: { entry_files: ["src/main.ts"] },
            reporters: { cascade: "full" },
          })}\n`,
          // The import that names the file comes last: a line separator in it ends a line.
          "src/main.ts": `import { box } from "./state.js";\nbox.shared = 1;\nfunction dead(): void {\n  hidden();\n}\nimport { hidden } from ${JSON.stringify(module)};\n`,
          "src/state.ts":
            "export class Box {\n  count = 0;\n  shared = 0;\n}\nexport const box = new Box();\n",
          "src/shape.ts": "export interface Unused {\n  u(): void;\n}\n",
          [name]: `import { box } from "./state.js";\nimport type { Unused } from "./shape.js";\nbox.count = 1;\nbox.shared = 2;\nexport class Other implements Unused {\n  u(): void {}\n}\nexport function hidden(): void {}\n`,
          "deadset-ignore.json": `${JSON.stringify({
            ignore: [
              {
                code: "DS1104",
                symbol: "ts://@example/paths/src/main.ts#forgotten",
                path: "src/main.ts",
                reason: "Kept for the next release.",
              },
            ],
          })}\n`,
        }),
      );
      const baseline = join(outputDir(), "baseline.json");
      const got = analyze(
        root,
        ["--format=text", "--format=sarif", `--baseline-write=${baseline}`],
        root,
      );

      if (faults) {
        expect(got.code).toBe(3);
        expect(got.err).toContain("product-fault");
        return;
      }
      expect(got.err).not.toContain("run failure");
      expect(got.code).toBe(1);
      const report = reportOf(got);
      expect(validate(report)).toEqual([]);
      for (const location of schemaPathLocations()) {
        const named = valuesAt(report, location);
        for (const path of named) {
          expect(() => lstatSync(join(root, path)), `${location} names ${path}`).not.toThrow();
        }
        if (NAMING_THE_FILE.includes(location)) {
          expect(named, location).toContain(name);
        }
      }
      const rows = (JSON.parse(readFileSync(baseline, "utf8")) as { baseline: { path: string }[] })
        .baseline;
      expect(rows.length).toBeGreaterThan(0);
      for (const row of rows) {
        expect(() => lstatSync(join(root, row.path)), row.path).not.toThrow();
      }
      expect(findingsOf(got).map(findingSummary)).toEqual(
        PATH_CLASS_FINDINGS.map((line) => line.replaceAll("%s", name)),
      );
    },
    LOAD_TIMEOUT,
  );
});

describe("an export whose name is no identifier", () => {
  it(
    "keeps the declaration it exports, and spells the alias with escapes",
    () => {
      const root = unsafeTarget("library", {
        "src/main.ts": String.raw`const a = 1;
const b = 2;
export { a as "\u001b[31mX", b as "\uD800" };
export const c = 3;
`,
      });
      const got = analyze(root, [], root);
      const found = findingsOf(got).map((one) => [
        one["code"],
        (one["symbol"] as { ref: string }).ref,
      ]);

      expect(validate(reportOf(got))).toEqual([]);
      expect(found.filter(([code]) => code === "DS1002")).toEqual([]);
      expect(found.map(([, ref]) => ref).sort()).toEqual([
        "ts://@example/unsafe/src/main.ts#'\\u{1B}[31mX':alias",
        "ts://@example/unsafe/src/main.ts#'\\u{D800}':alias",
        "ts://@example/unsafe/src/main.ts#c",
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "keeps what a namespace re-export under such a name carries",
    () => {
      const root = unsafeTarget("library", {
        "src/main.ts": String.raw`export * as "\u001b[31mX" from "./x.js";
export * as plain from "./y.js";
`,
        "src/x.ts": "export const p = 1;\n",
        "src/y.ts": "export const q = 2;\n",
      });
      const refs = findingsOf(analyze(root, [], root)).map(
        (one) => (one["symbol"] as { ref: string }).ref,
      );

      expect(refs.filter((ref) => ref.includes("x.ts"))).toEqual([]);
      expect(refs).toContain("ts://@example/unsafe/src/main.ts#'\\u{1B}[31mX':alias");
    },
    LOAD_TIMEOUT,
  );
});

describe("a key holding a character of the unsafe set", () => {
  it(
    "is reported under an escaped spelling a root copied from the finding names",
    () => {
      const files = {
        "src/main.ts": 'import { Box } from "./box.js";\nconsole.log(new Box().read());\n',
        "src/box.ts": String.raw`export class Box {
  "\u001b[31mX" = 1;
  "a\u0000b" = 2;
  "safe\u202E.exe" = 3;
  "x\u2028y" = 4;
  "\uD800" = 5;
  read(): number {
    return 0;
  }
}
`,
      };
      const first = analyze(unsafeTarget("application", files), [], tmpdir());
      const refs = findingsOf(first)
        .filter((one) => one["code"] === "DS1003")
        .map((one) => (one["symbol"] as { ref: string }).ref)
        .sort();

      expect(validate(reportOf(first))).toEqual([]);
      expect(refs).toEqual([
        "ts://@example/unsafe/src/box.ts#Box.'\\u{1B}[31mX'",
        "ts://@example/unsafe/src/box.ts#Box.'\\u{D800}'",
        "ts://@example/unsafe/src/box.ts#Box.'a\\u{0}b'",
        "ts://@example/unsafe/src/box.ts#Box.'safe\\u{202E}.exe'",
        "ts://@example/unsafe/src/box.ts#Box.'x\\u{2028}y'",
      ]);
      const rooted = unsafeTarget("application", {
        ...files,
        "deadset.json": `${JSON.stringify({
          target: { kind: "application" },
          analysis: { min_confidence: "possible" },
          roots: { patterns: refs },
          ts: { entry_files: ["src/main.ts"] },
        })}\n`,
      });

      expect(findingsOf(analyze(rooted, [], tmpdir())).map((one) => one["code"])).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

// The cases above isolate their rule from serialization-contract; this one runs the
// default configuration, the class on, over this family's own shape: the open retention
// removes only the findings of data members it holds back and adds none.
describe("the open retention under the default configuration", () => {
  it("removes only data-member findings, and adds none, over an unused import and an unused local beside a member", () => {
    expect(
      openFiltered({
        "main.ts":
          'import { readFileSync } from "node:fs";\nclass M { spare = 1; }\nfunction f(): void { const unusedLocal = 1; }\nconsole.log(new M(), f);\n',
      }),
    ).toEqual({ removed: ["DS1003 M.spare"], added: [] });
  }, 60_000);
});
