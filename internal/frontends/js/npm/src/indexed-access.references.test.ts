import { rmSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { nodeHost } from "./node-host.ts";
import { targetConfigFiles, writeProject } from "../__test-helpers__/projects.ts";
import { runDirectories } from "./entries/run-directories.ts";
import { discoverProjects } from "./load/discover.ts";
import { inventory } from "./inventory/enumerate.ts";
import { references } from "./references.ts";
import { scopeForDir } from "./scope.ts";
import { openEngine } from "./session.ts";
import { runSession } from "../__test-helpers__/session.ts";

const TSCONFIG = JSON.stringify({
  compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", noEmit: true },
  include: ["main.ts"],
});

/**
 * The references to members the project `main` is the one file of makes, each as
 * `<from> -> <to>` by declaration name.
 */
function referencesOf(main: string): readonly string[] {
  const root = writeProject({ "tsconfig.json": TSCONFIG, "main.ts": main });
  try {
    const host = nodeHost();
    const engine = openEngine({ collectTiming: false });
    const configFiles = targetConfigFiles(discoverProjects(engine, host, scopeForDir(host, root)));
    const found = new Set<string>();
    runSession(engine, configFiles, (project) => {
      const held = inventory(project, host, root);
      const names = new Map(held.symbols.map((symbol) => [symbol.id, symbol.name]));
      const read = references(project, held, root, {
        testFile: () => false,
        directories: runDirectories(host, root, (fileName, text) =>
          engine.parseSourceFile(fileName, text),
        ),
      });
      for (const one of read.references) {
        const to = names.get(one.to) ?? one.to;
        if (to.includes(".")) {
          found.add(`${names.get(one.from) ?? one.from} -> ${to}`);
        }
      }
      return held;
    });
    return [...found].sort();
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

describe("the references an indexed access makes", () => {
  // Each case asserts the key its calls fix, not what else the type parameters' constraints admit.
  it("are made where a type reference passes a type parameter on to the generic indexing by it", () => {
    expect(
      referencesOf(
        [
          "interface Payload { a: string; b: number }",
          "type Boxed<K extends keyof Payload> = { value: Payload[K] };",
          'function box<K extends "a" | "b">(): Boxed<K> { return undefined as never; }',
          'export const boxed = box<"a">();',
          "",
        ].join("\n"),
      ),
    ).toEqual(expect.arrayContaining(["boxed -> Payload.a"]));
  });

  it("are made through a function type and a call signature the generic indexing by its type parameter returns", () => {
    expect(
      referencesOf(
        [
          "interface Payload { a: string; b: number; c: boolean }",
          'function viaFunctionType<K extends "a" | "c">(): () => Payload[K] {',
          "  return () => undefined as never;",
          "}",
          'function viaCallSignature<K extends "b" | "c">(): { <T>(seed: T): Payload[K] } {',
          "  return () => undefined as never;",
          "}",
          'export const read = [viaFunctionType<"a">(), viaCallSignature<"b">()];',
          "",
        ].join("\n"),
      ),
    ).toEqual(expect.arrayContaining(["read -> Payload.a", "read -> Payload.b"]));
  });
});
