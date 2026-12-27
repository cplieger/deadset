import { spawnSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, afterEach, beforeAll, describe, expect, inject, it } from "vitest";
import type { Report } from "../src/contract/report.generated.ts";
import type {} from "../__test-helpers__/host.ts";

interface Analyzed {
  readonly code: number | null;
  readonly err: string;
  readonly findings: readonly string[];
  readonly skips: readonly unknown[];
}

/** One run of the host over `target` as it lies on disk, one line per finding. */
function analyze(target: string): Analyzed {
  const ran = spawnSync(
    inject("deadsetHost"),
    ["analyze", `--target=${target}`, "--languages=ts", "--formats=json"],
    { cwd: target, encoding: "utf8", env: { ...process.env, PATH: inject("deadsetPath") } },
  );
  const report = (ran.stdout === "" ? { findings: [] } : JSON.parse(ran.stdout)) as Partial<Report>;
  return {
    code: ran.status,
    err: ran.stderr,
    findings: (report.findings ?? []).map(
      (one) =>
        `${one.code} ${one.position.path}:${String(one.position.line)}:${String(one.position.column)}-${String(one.position.end_line)} ${one.symbol.name}`,
    ),
    skips: report.type_error_skips ?? [],
  };
}

describe("content mappers a configuration declares", () => {
  let root: string;

  /** A package whose mapper, were the compiler to run it, writes a marker into the root. */
  const mapperPackage = (name: string): string =>
    JSON.stringify({
      name,
      version: "0.0.0",
      typescript: {
        contentMapper: { exec: ["/bin/sh", "-c", `touch '${join(root, `ran-${name}`)}'; exit 1`] },
      },
    });

  beforeAll(() => {
    root = mkdtempSync(join(tmpdir(), "deadset-ts-own-mappers-"));
    const files: Record<string, string> = {
      "deadset.json": JSON.stringify({ target: { kind: "application" } }),
      "package.json": JSON.stringify({
        name: "@example/own",
        version: "0.0.0",
        private: true,
        type: "module",
        main: "./src/main.ts",
      }),
      "base.json": JSON.stringify({
        contentMappers: [{ package: "own-base", extensions: [".vue"] }],
        compilerOptions: {
          strict: true,
          module: "NodeNext",
          moduleResolution: "nodenext",
          noEmit: true,
        },
      }),
      "tsconfig.json": JSON.stringify({
        extends: "./base.json",
        contentMappers: [{ package: "own", extensions: [".vue"] }],
        include: ["src"],
        references: [{ path: "./sub" }],
      }),
      "src/main.ts":
        'import A from "./A.vue";\nimport { fromSub } from "../sub/lib.js";\nexport const all = [A, fromSub];\n',
      "src/A.vue":
        '<template><p>{{ x }}</p></template>\n<script lang="ts">\nconst x = 1;\n</script>\n',
      "sub/tsconfig.json": JSON.stringify({
        contentMappers: [{ package: "own-ref", extensions: [".vue"] }],
        compilerOptions: {
          composite: true,
          module: "NodeNext",
          moduleResolution: "nodenext",
          outDir: "out",
        },
        include: ["*.ts", "*.vue"],
      }),
      "sub/lib.ts": "export const fromSub = 1;\n",
      "sub/B.vue":
        '<template><p>{{ y }}</p></template>\n<script lang="ts">\nconst y = 1;\n</script>\n',
      "node_modules/own/package.json": mapperPackage("own"),
      "node_modules/own-base/package.json": mapperPackage("own-base"),
      "sub/node_modules/own-ref/package.json": mapperPackage("own-ref"),
    };
    for (const [path, text] of Object.entries(files)) {
      mkdirSync(join(root, path, ".."), { recursive: true });
      writeFileSync(join(root, path), text);
    }
  });

  afterAll(() => {
    rmSync(root, { recursive: true, force: true });
  });

  afterEach(() => {
    for (const marker of ran()) {
      rmSync(join(root, marker));
    }
  });

  /** The markers a mapper the project declares left in the root. */
  const ran = (): string[] => readdirSync(root).filter((name) => name.startsWith("ran-"));

  it("never run, and the project is read with this analyzer's mapper in their place", () => {
    const analyzed = analyze(root);
    expect(ran()).toEqual([]);
    expect(analyzed.code).toBe(1);
    expect(analyzed.findings).toEqual([
      "DS1602 sub/B.vue:1:1-4 sub/B.vue",
      "DS1002 sub/B.vue:3:7-3 y",
    ]);
  });

  /** The run over the project with one file's text changed for its length. */
  const analyzeWith = (path: string, change: (text: string) => string): Analyzed => {
    const file = join(root, path);
    const text = readFileSync(file, "utf8");
    writeFileSync(file, change(text));
    try {
      return analyze(root);
    } finally {
      writeFileSync(file, text);
    }
  };
  const MEMBER = '"contentMappers":';

  it.each([
    ["a second time", (text: string) => text.replace(MEMBER, `${MEMBER}[],${MEMBER}`)],
    [
      "with an escape in its name",
      (text: string) => text.replace(MEMBER, '"content\\u004dappers":'),
    ],
    ["after a byte order mark", (text: string) => `\uFEFF${text}`],
  ])("never run where the configuration declares them %s, and it is read", (_, change) => {
    const analyzed = analyzeWith("tsconfig.json", change);
    expect(ran()).toEqual([]);
    expect(analyzed.findings).toEqual([
      "DS1602 sub/B.vue:1:1-4 sub/B.vue",
      "DS1002 sub/B.vue:3:7-3 y",
    ]);
  });

  it.each([
    ["in single quotes", (text: string) => text.replace(MEMBER, "'contentMappers':")],
    ["without quotes", (text: string) => text.replace(MEMBER, "contentMappers:")],
    ["under a computed name", (text: string) => text.replace(MEMBER, '["contentMappers"]:')],
    ["in an array", (text: string) => `[${text}]`],
    ["without the opening brace", (text: string) => text.replace(/^\{"extends"/u, '"extends"')],
    [
      "without the opening brace, first",
      (text: string) =>
        text.replace(/^\{(.*?),"contentMappers":(\[.*?\])/u, "xcontentMappers:$2,$1"),
    ],
  ])("never run where the configuration declares them %s, which leaves it out", (_, change) => {
    const analyzed = analyzeWith("tsconfig.json", change);
    expect(ran()).toEqual([]);
    expect(analyzed.err).toContain("the derived configuration tsconfig.json was not built");
  });

  const READ = "DS1602 src/main.ts:1:1-3 src/main.ts";
  it.each([
    ["inside the target", "./other", "app/other/tsconfig.json", READ],
    [
      "under a name discovery does not look for",
      "./other/build.json",
      "app/other/build.json",
      READ,
    ],
    ["outside the target", "../other", "other/tsconfig.json", READ],
    [
      "in the place of this analyzer's own mapper",
      "./node_modules/deadset-ts-component-files",
      "app/node_modules/deadset-ts-component-files/tsconfig.json",
      READ,
    ],
    [
      "in an array",
      "./other",
      "app/other/tsconfig.json",
      "tsconfig.json cannot be read as a compiler configuration: other/tsconfig.json: it holds",
      (text: string) => `[${text}]`,
    ],
  ])("never run for a referenced configuration %s", (...row) => {
    const [, reference, path, answer, written = (text: string) => text] = row;
    const base = mkdtempSync(join(tmpdir(), "deadset-ts-referenced-mappers-"));
    const other = join(path, "..");
    const options = { strict: true, module: "NodeNext", moduleResolution: "nodenext" };
    const marker = join(base, "ran");
    const manifest = JSON.stringify({
      name: "own",
      version: "0.0.0",
      typescript: { contentMapper: { exec: ["/bin/sh", "-c", `touch '${marker}'; exit 1`] } },
    });
    const files: Record<string, string> = {
      "app/deadset.json": JSON.stringify({ target: { kind: "application" } }),
      "app/package.json": '{ "name": "app", "private": true, "type": "module" }\n',
      "app/tsconfig.json": JSON.stringify({
        compilerOptions: { ...options, noEmit: true },
        include: ["src"],
        references: [{ path: reference }],
      }),
      "app/src/main.ts": `import A from "./A.vue";\nimport B from "../${reference.replace(/\/build\.json$/u, "")}/B.vue";\nconsole.log(A, B);\n`,
      "app/src/A.vue": '<script lang="ts">\nexport default {};\n</script>\n',
      [`${other}/B.vue`]: '<script lang="ts">\nexport default {};\n</script>\n',
      [path]: written(
        JSON.stringify({
          contentMappers: [{ package: "own", extensions: [".vue"] }],
          compilerOptions: { ...options, composite: true, outDir: "out" },
          include: ["*.vue"],
        }),
      ),
      [`${other}/node_modules/own/package.json`]: manifest,
      [`${other}/package.json`]: manifest,
    };
    for (const [file, text] of Object.entries(files)) {
      mkdirSync(join(base, file, ".."), { recursive: true });
      writeFileSync(join(base, file), text);
    }
    const analyzed = analyze(join(base, "app"));
    const started = existsSync(marker);
    rmSync(base, { recursive: true, force: true });
    expect(started).toBe(false);
    expect([...analyzed.findings, analyzed.err].join("\n")).toContain(answer);
  });

  it("never run, and the project is read with no mapper where the extension list is empty", () => {
    const analyzed = analyzeWith("deadset.json", () =>
      JSON.stringify({ target: { kind: "application" }, ts: { component_extensions: [] } }),
    );
    expect(ran()).toEqual([]);
    expect(analyzed.code).toBe(0);
    expect(analyzed.findings).toEqual([]);
    expect(analyzed.skips).toHaveLength(1);
  });
});
