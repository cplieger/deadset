import { afterAll, describe, expect, it } from "vitest";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { analyzeRoot } from "../../__test-helpers__/projects.ts";
import { openEngine } from "../session.ts";

/** Parses the build scripts, which no program of the fixture holds. */
const parser = openEngine({ collectTiming: false });
afterAll(() => {
  parser.close();
});

/** A project whose files only the bundler calls of its build scripts name. */
const BUILT = analyzeRoot(fixture("projects", "build-scripts"), {
  references: { testFiles: [] },
  roots: {
    patterns: [],
    entryFiles: [],
    testFiles: [],
    publishedAPI: false,
    parse: (fileName, text) => parser.parseSourceFile(fileName, text),
  },
});
const SYMBOLS = BUILT.inventories[0]?.symbols ?? [];
const ROOTS = BUILT.roots[0]?.liveUnderReachability ?? [];

/** The rules that root one file of the fixture, by its path. */
function rulesRooting(path: string): string[] {
  const file = SYMBOLS.find((symbol) => symbol.kind === "file" && symbol.position.path === path);
  return ROOTS.filter((root) => root.id === file?.id).map((root) => `${root.kind} ${root.source}`);
}

describe("the entries a build script's bundler call names", () => {
  it.each([
    ["src/browser.ts", "src/browser.ts"],
    ["src/worker-entry.ts", "src/worker-entry.ts"],
    ["src/pages/home.ts", "src/pages/*.ts"],
    ["src/pages/about.ts", "src/pages/*.ts"],
    ["src/app.ts", "./src/app.ts"],
    ["src/lib.ts", "../src/lib.ts"],
    ["src/rolled.ts", "src/rolled.ts"],
    ["src/ran.ts", "src/ran.ts"],
    ["src/iife.ts", "src/iife.ts"],
    ["src/callback.ts", "src/callback.ts"],
  ])("root %s", (path, source) => {
    expect(rulesRooting(path)).toEqual([`bundler-entry ${source}`]);
  });

  it.each([
    ["src/request.ts", "a module request webpack resolves as a package"],
    ["src/computed.ts", "a template with a substitution"],
    ["src/unbuilt.ts", "the call of a module that is no bundler named here"],
    ["src/uncalled.ts", "the call in a function nothing the script runs calls"],
    ["src/shadowed.ts", "the call of a parameter that shadows the bundler's import"],
    ["src/reassigned.ts", "the options of a `let` binding the script reassigns"],
  ])("root nothing for %s, written as %s", (path) => {
    expect(rulesRooting(path)).toEqual([]);
  });
});
