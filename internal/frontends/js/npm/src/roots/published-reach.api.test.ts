import { describe, expect, it } from "vitest";
import { analyzeProject } from "../../__test-helpers__/projects.ts";

const LOAD_TIMEOUT = 60_000;

const MANIFEST = `${JSON.stringify({
  name: "@example/lib",
  type: "module",
  exports: { ".": "./src/index.ts" },
})}\n`;

describe("the published API of a library", () => {
  it(
    "holds, as guessed, every declaration spelled as a type name the checker leaves unanswered",
    () => {
      const text = [
        "export function take(value: Hidden, later: Promise<number>): void {",
        "  void value;",
        "  void later;",
        "}",
        "interface Hidden {",
        "  h: number;",
        "}",
        "",
      ].join("\n");
      const unanswered = new Set([text.indexOf(": Hidden") + 1, text.indexOf(": Promise") + 1]);
      const analyzed = analyzeProject(
        { "package.json": MANIFEST, "src/index.ts": text },
        {
          roots: { patterns: [], entryFiles: [], testFiles: [], publishedAPI: true },
          panicsOn: (accessor, locations) =>
            accessor === "getSymbolAtLocation" &&
            locations.some((location) =>
              [...unanswered].some((at) => location.endsWith(`/src/index.ts:${String(at)}`)),
            ),
        },
      );
      const refs = new Map(
        (analyzed.inventories[0]?.symbols ?? []).map((symbol) => [
          symbol.id,
          symbol.ref.slice("ts://@example/lib/src/index.ts#".length),
        ]),
      );
      const [rooted] = analyzed.roots;

      expect(rooted?.unanswered.map((id) => refs.get(id) ?? id)).toEqual(["Hidden"]);
      expect(
        rooted?.liveUnderReachability
          .filter((root) => root.kind === "published-api")
          .map((root) => refs.get(root.id) ?? root.id),
      ).toEqual(["take", "Hidden", "Hidden.h"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds, as guessed, the declaration an unanswered type name spells with an escape",
    () => {
      const text = [
        String.raw`export function take(value: H\u0069dden): void {`,
        "  void value;",
        "}",
        "interface Hidden {",
        "  h: number;",
        "}",
        "",
      ].join("\n");
      const at = text.indexOf(": H") + 1;
      const analyzed = analyzeProject(
        { "package.json": MANIFEST, "src/index.ts": text },
        {
          roots: { patterns: [], entryFiles: [], testFiles: [], publishedAPI: true },
          panicsOn: (accessor, locations) =>
            accessor === "getSymbolAtLocation" &&
            locations.some((location) => location.endsWith(`/src/index.ts:${String(at)}`)),
        },
      );
      const refs = new Map(
        (analyzed.inventories[0]?.symbols ?? []).map((symbol) => [
          symbol.id,
          symbol.ref.slice("ts://@example/lib/src/index.ts#".length),
        ]),
      );
      const [rooted] = analyzed.roots;

      expect(rooted?.unanswered.map((id) => refs.get(id) ?? id)).toEqual(["Hidden"]);
      expect(
        rooted?.liveUnderReachability
          .filter((root) => root.kind === "published-api")
          .map((root) => refs.get(root.id) ?? root.id),
      ).toEqual(["take", "Hidden", "Hidden.h"]);
    },
    LOAD_TIMEOUT,
  );
});
