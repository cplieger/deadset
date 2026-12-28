import { rmSync } from "node:fs";
import { afterAll, describe, expect, it } from "vitest";
import { readRunOf } from "../__test-helpers__/host.ts";
import { writeProject } from "../__test-helpers__/projects.ts";

const roots: string[] = [];
afterAll(() => {
  for (const root of roots) {
    rmSync(root, { recursive: true, force: true });
  }
});

/** What a run reports about one classic script, each finding as its code and the name it is about. */
function reported(
  script: string,
  dependencies: Readonly<Record<string, string>> = {},
  files: Readonly<Record<string, string>> = {},
): readonly string[] {
  const root = writeProject({
    "package.json": `${JSON.stringify({ name: "legacy", version: "1.0.0", private: true, main: "src/legacy.cjs", dependencies })}\n`,
    "tsconfig.json": `${JSON.stringify({
      compilerOptions: { allowJs: true, checkJs: false, noEmit: true, target: "ES2022", types: [] },
      include: ["src"],
    })}\n`,
    "src/legacy.cjs": script,
    ...files,
  });
  roots.push(root);
  const { report } = readRunOf(root, {
    document: JSON.stringify({ target: { kind: "application" } }),
  });
  return report.findings.map(
    (finding) => `${finding.code} ${finding.symbol.ref.replace(/^.*#(?=.)/u, "")}`,
  );
}

describe("a name in the body of a `with` statement", () => {
  it("holds each declaration it may stand for, what those reach, and the code around it", () => {
    const found = reported(`
function named() { return reached(); }
function reached() { return 1; }
function assigned() { return 2; }
function spelled() { return 3; }
function unnamed() { return 4; }
class Box { open() { return 5; } }
class Shut { open2() { return 6; } }
function run(o) {
  let kept = 0;
  with (o) {
    kept = named();
    assigned = Box;
    use("spelled");
  }
  new Shut();
}
run({});
`);

    expect(found).toEqual(["DS1002 unnamed", "DS1003 Shut.open2"]);
  });

  it("holds the members of what a value named there is made of, however the body uses it", () => {
    const found = reported(`
class State {
  count = 1;
  onOpen() { return new Inner(); }
  *[Symbol.iterator]() { yield 1; }
}
class Inner { deep() { return 1; } }
class Numbered { 1() { return 1; } "-2"() { return 2; } }
class Other { never() { return 1; } }
const state = new State();
function start(o, key) {
  with (o) {
    JSON.stringify(state);
    state[key]();
    for (const one of state) { use(one); }
  }
}
start({}, "onOpen");
with ({ value: new Numbered() }) { value[1](); value[-2](); }
new Other();
`);

    expect(found).toEqual(["DS1003 Other.never"]);
  });

  it("holds a file a text in the body names, with all it declares", () => {
    const found = reported(
      `
with ({ use() {} }) {
  new Worker("./job.js?mode=1");
  navigator.serviceWorker.register("./sw.js");
  import("./lib.mjs").then(use);
}
`,
      {},
      {
        "src/job.js": "function atWork() { return 1; }\n",
        "src/sw.js": "function onFetch() { return 1; }\n",
        "src/lib.mjs": "export function viaImport() { return 1; }\n",
        "src/left.mjs": "export function nobody() { return 1; }\n",
        "src/sw.js.ts": "export function beside() { return 1; }\n",
      },
    );

    expect(found).toEqual([
      expect.stringContaining("src/left.mjs"),
      "DS1001 nobody",
      expect.stringContaining("src/sw.js.ts"),
      "DS1001 beside",
    ]);
  });

  it("keeps the package a call in the body names", () => {
    const found = reported(
      `with ({ all: { load: require } }) { all["load"]("left-pad"); (0, all.load)("mid-pad"); }\n`,
      { "left-pad": "1.0.0", "mid-pad": "1.0.0", "right-pad": "1.0.0" },
    );

    expect(found.filter((one) => one.includes("pad"))).toEqual([
      expect.stringContaining("right-pad"),
    ]);
  });
});
