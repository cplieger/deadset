import { readFileSync, rmSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";
import { treeFindings } from "../../__test-helpers__/tree-findings.ts";
import { detected, type Detected } from "../../__test-helpers__/detected.ts";
import { openEngine } from "../session.ts";
import { isolatedDocument } from "../../__test-helpers__/isolated.ts";

const TARGET = fixture("projects", "named-members");

/** The fixture swept for production under its own configuration, with the shipped detectors. */
function sweepFixture(): Detected {
  const document = join(TARGET, "deadset.json");
  return detected(TARGET, { document: isolatedDocument(readFileSync(document, "utf8")) });
}

describe("reflective lookup", () => {
  const swept = sweepFixture();

  it("retains each member a literal key of an element access or a global Reflect call spells, at the key, unless a typed key reads it", () => {
    expect(
      swept.retained
        .filter((held) => held.class === "reflective-lookup")
        .map((held) => {
          const name = swept.matrix.union.symbols.find((symbol) => symbol.id === held.id)?.name;
          return `${name ?? held.id} ${held.site.path}:${String(held.site.line)}:${String(held.site.column)} ${held.detail}`;
        }),
    ).toEqual([
      'Server.refresh src/main.ts:11:8 looked up by ["refresh"]',
      "Server.hidden src/main.ts:14:21 looked up by Reflect.has",
    ]);
  });

  it("holds back nothing a computed key, a local Reflect or a private name's spelling reaches", () => {
    const dead = swept.dead.map(
      (candidate) =>
        swept.matrix.union.symbols.find((symbol) => symbol.id === candidate.id)?.name ?? "",
    );

    expect(dead).toContain("Server.restart");
    expect(dead).toContain("Server.#token");
  });
});

const SERVER = "export class Server {\n  restart(): void {}\n}\n";

function lookedUp(files: Readonly<Record<string, string>>): string[] {
  const root = writeProject({
    "package.json": '{ "name": "app", "private": true, "type": "module", "main": "./main.ts" }\n',
    "server.ts": SERVER,
    ...files,
  });
  try {
    const engine = openEngine({ collectTiming: false });
    const swept = detected(root, { document: '{ "target": { "kind": "application" } }', engine });
    return swept.retained
      .filter((held) => held.class === "reflective-lookup")
      .map((held) => {
        const name = swept.matrix.union.symbols.find((symbol) => symbol.id === held.id)?.name;
        return `${name ?? held.id} ${held.site.path}:${String(held.site.line)}:${String(held.site.column)} ${held.detail}`;
      });
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

describe("an element access with a literal key", () => {
  it("holds back nothing through a receiver whose type maps every string key", () => {
    expect(
      lookedUp({
        "main.ts": [
          'import { Server } from "./server.js";',
          "const handlers: Record<string, () => void> = {};",
          'handlers["restart"]?.();',
          "console.log(new Server());",
          "",
        ].join("\n"),
      }),
    ).toEqual([]);
  });

  it("retains what the key spells through a receiver typed any, though any answers every key", () => {
    expect(
      lookedUp({
        "main.ts": [
          'import { Server } from "./server.js";',
          "const loose: any = new Server();",
          'loose["restart"]();',
          "",
        ].join("\n"),
      }),
    ).toEqual(['Server.restart main.ts:3:7 looked up by ["restart"]']);
  });
});

describe("a text a call is handed beside a value", () => {
  const registry = {
    "node_modules/registry/package.json": '{ "name": "registry", "types": "./index.d.ts" }\n',
    "node_modules/registry/index.d.ts":
      "export declare function get(target: object, key: string): unknown;\n",
  };

  it("holds back the member of the value's type it names, where the function is none of the target's", () => {
    expect(
      lookedUp({
        ...registry,
        "main.ts": [
          'import { get } from "registry";',
          'import { Server } from "./server.js";',
          'get(Server.prototype, "restart");',
          "",
        ].join("\n"),
      }),
    ).toEqual(['Server.restart main.ts:3:23 named by "restart" beside its object']);
  });

  it("holds back nothing where the value has no such member, or the target declares the function", () => {
    expect(
      lookedUp({
        ...registry,
        "main.ts": [
          'import { get } from "registry";',
          'import { Server } from "./server.js";',
          "function log(text: string, server: Server): void {",
          "  console.log(text, server);",
          "}",
          'get({ port: 1 }, "restart");',
          'log("restart", new Server());',
          "",
        ].join("\n"),
      }),
    ).toEqual([]);
  });
});

describe("a Reflect call where the project augments the global Reflect", () => {
  const found = treeFindings({
    "main.ts": [
      "class Server {",
      "  restart(): void {}",
      "}",
      'Reflect.has(new Server(), "restart");',
      "",
    ].join("\n"),
    "reflect.d.ts": [
      "export {};",
      "declare global {",
      "  namespace Reflect {",
      "    function trace(): void;",
      "  }",
      "}",
      "",
    ].join("\n"),
  });

  it("still reads the global Reflect, so the member its key spells is retained", () => {
    expect(found.filter((one) => one.includes("Server."))).toEqual([]);
  });
});
