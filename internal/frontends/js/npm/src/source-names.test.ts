import { describe, expect, it } from "vitest";
import { filesByName, sourcesNamed } from "./source-names.ts";

/** What one output of the package at `/pkg` is built from, of the files given below it. */
function built(output: string, files: readonly string[], name: unknown = "pkg"): string[] {
  return sourcesNamed(
    { dir: "/pkg", name, holds: (file) => !file.startsWith("/pkg/nested/") },
    `/pkg/${output}`,
    filesByName(files.map((file) => `/pkg/${file}`)),
  ).map((file) => file.slice("/pkg/".length));
}

describe("the source an output is built from", () => {
  it.each([
    ["the file of its name", "dist/index.js", ["src/cli.ts", "src/index.ts"], ["src/index.ts"]],
    ["the file of its path", "dist/cli/main.js", ["src/cli/main.ts"], ["src/cli/main.ts"]],
    ["a file below a format's directory", "dist/esm/index.mjs", ["src/index.ts"], ["src/index.ts"]],
    ["a file of a minified output", "dist/index.min.js", ["src/index.ts"], ["src/index.ts"]],
    ["a file beside the output", "index.js", ["src/index.tsx"], ["src/index.tsx"]],
    ["a file outside src", "dist/index.js", ["source/index.ts"], ["source/index.ts"]],
  ])("is %s", (_, output, files, sources) => {
    expect(built(output, files)).toEqual(sources);
  });

  it("is the nearest file of the name, and the one in src where several are as near", () => {
    expect(built("dist/index.js", ["src/deep/index.ts", "source/index.ts"])).toEqual([
      "source/index.ts",
    ]);
    expect(built("dist/index.js", ["examples/index.ts", "src/index.ts"])).toEqual(["src/index.ts"]);
    expect(built("dist/index.js", ["esm/index.ts", "lib/index.ts"])).toEqual([
      "esm/index.ts",
      "lib/index.ts",
    ]);
  });

  it("is the index of a package whose name the output has, however the words are separated", () => {
    expect(built("dist/mobxreact.mjs", ["src/index.ts"], "mobx-react")).toEqual(["src/index.ts"]);
    expect(built("dist/react.js", ["src/index.ts"], "@emotion/react")).toEqual(["src/index.ts"]);
    expect(built("dist/emotion-react.cjs.js", ["src/index.ts"], "@emotion/react")).toEqual([
      "src/index.ts",
    ]);
    expect(built("dist/other.js", ["src/index.ts"], "mobx-react")).toEqual([]);
  });

  it("is every file of src a wildcard's name stands for", () => {
    const files = ["src/a.ts", "src/deep/b.ts", "test/c.ts"];

    expect(built("esm/*.mjs", files)).toEqual(["src/a.ts", "src/deep/b.ts"]);
    expect(built("dist/deep/*.js", files)).toEqual(["src/deep/b.ts"]);
    expect(built("src/deep/*.tsx", files)).toEqual(["src/deep/b.ts"]);
    expect(built("dist/*.js", ["test/c.ts"])).toEqual([]);
  });

  it("is no declaration file, no file of another package and none where no name matches", () => {
    expect(built("dist/index.js", ["src/index.d.ts", "nested/src/index.ts"])).toEqual([]);
    expect(built("dist/bundle.js", ["src/index.ts"], undefined)).toEqual([]);
  });
});
