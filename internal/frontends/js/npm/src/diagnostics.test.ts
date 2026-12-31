import { describe, expect, it } from "vitest";
import type { RunAnalysis } from "./analysis.ts";
import { diagnostics } from "./diagnostics.ts";

const read = {
  notBuilt: [],
  componentsUnread: [{ configFile: "/t/tsconfig.json", reason: "the mapper did not start" }],
  unfound: [
    { configFile: "/t/tsconfig.json", what: "library", error: "TS2318: Cannot find lib" },
    { configFile: "/t/tsconfig.json", what: "option", error: "TS5023: Unknown option" },
  ],
  unread: [
    { kind: "manifest", configFile: "/t/tsconfig.json", manifest: "/t/tools/package.json" },
    { kind: "ignore-file", path: "/t/.gitignore", reason: "EACCES" },
  ],
  componentWarnings: [{ path: "src/a.vue", line: 3, reason: "a line break inside the tag" }],
} as unknown as RunAnalysis["run"];

describe("diagnostics", () => {
  it("names every input read in part below the target root, in the order a reader meets them", () => {
    expect(diagnostics(read, "/t")).toEqual([
      "tsconfig.json: its component files are not read: the mapper did not start",
      "tsconfig.json: TS2318: Cannot find lib: the configuration is analyzed without that library",
      "tsconfig.json: TS5023: Unknown option: the configuration is analyzed without that option",
      "tools/package.json does not parse, so the manifest facts of the program formed for its package are unanswered: correct the manifest",
      ".gitignore cannot be read, so the JavaScript files it would ignore are analyzed: EACCES",
      "src/a.vue:3: a <script> start tag that begins a line is not read as a block: a line break inside the tag",
    ]);
  });
});
