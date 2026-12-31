import { describe, expect, it } from "vitest";
import { loadsUnnamed, toolTexts } from "./tool-configuration.ts";
import type { Host } from "./host.ts";

/** A host over the files given by their path below `/pkg`. */
function hostOf(files: Readonly<Record<string, string>>): Host {
  const paths = Object.keys(files).map((path) => `/pkg/${path}`);
  return {
    readFile: (path: string) => files[path.slice("/pkg/".length)] ?? "",
    readDirectory: (dir: string) => {
      const names = paths
        .filter((path) => path.startsWith(`${dir}/`))
        .map((path) => path.slice(dir.length + 1).split("/"));
      return [...new Map(names.map(([name = "", ...rest]) => [name, rest.length > 0]))].map(
        ([name, directory]) => ({ name, directory }),
      );
    },
  } as unknown as Host;
}

describe("the text of a package's tool configuration", () => {
  it("holds the members a tool reads with their names, and none that describe the package", () => {
    const [members] = toolTexts(hostOf({}), "/pkg", {
      name: "app",
      description: "uses husky",
      keywords: ["ava"],
      devDependencies: { husky: "4" },
      husky: { hooks: { "pre-commit": "lint-staged" } },
    });

    expect(members).toBe('{"husky":{"hooks":{"pre-commit":"lint-staged"}}}');
  });

  it("holds each document whose name or directory starts with a dot, but for an editor's", () => {
    const texts = toolTexts(
      hostOf({
        ".lintstagedrc": "a",
        ".simple-git-hooks.json": "b",
        ".changeset/config.json": "c",
        ".changeset/README.md": "no document",
        ".vscode/settings.json": "an editor's",
        "tsconfig.json": "no dot",
        ".cache.json": "x".repeat(100_001),
      }),
      "/pkg",
      {},
    );

    expect(texts).toEqual(["{}", "lintstaged\na", "simple-git-hooks\nb", "\nc", "typescript"]);
  });
});

describe("a package a tool loads unnamed", () => {
  it.each([
    ["vitest", "@vitest/coverage-v8", true],
    ["size-limit", "@size-limit/file", true],
    ["jest", "jest-environment-jsdom", true],
    ["jest", "@vitest/coverage-v8", false],
    ["rollup", "rollup-plugin-terser", false],
  ])("of %s: %s is %s", (tool, name, loaded) => {
    expect(loadsUnnamed(tool, name)).toBe(loaded);
  });
});
