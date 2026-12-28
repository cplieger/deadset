import { rmSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { nodeHost } from "./node-host.ts";
import { contractDocument, fixture } from "../__test-helpers__/fixtures.ts";
import {
  type Analyzed,
  analyzeProject,
  analyzeRoot,
  targetConfigFiles,
  writeProject,
} from "../__test-helpers__/projects.ts";
import { discoverProjects } from "./load/discover.ts";
import { type InventorySymbol, type Visibility } from "./inventory.ts";
import { inventory } from "./inventory/enumerate.ts";
import { positionKey } from "./position.ts";
import { UNANSWERED } from "./query.ts";
import { scopeForDir } from "./scope.ts";
import { openEngine } from "./session.ts";
import { runSession } from "../__test-helpers__/session.ts";
import { isRef } from "../__test-helpers__/ref-grammar.ts";
import { isUnsafe } from "./ref.ts";
import { treeFindings } from "../__test-helpers__/tree-findings.ts";

/** The fixture holding one instance of every declaration form, enumerated afresh per case. */
function everyDeclaration(): Analyzed {
  return analyzeRoot(fixture("projects", "every-declaration"));
}

function symbolsOf(analyzed: Analyzed): readonly InventorySymbol[] {
  return analyzed.inventories[0]?.symbols ?? [];
}

/** The golden table: one symbol per line, so a diff names the declarations that moved. */
function goldenText(symbols: readonly InventorySymbol[]): string {
  const rows = symbols.map((symbol) =>
    JSON.stringify({
      id: symbol.id,
      kind: symbol.kind,
      name: symbol.name,
      ref: symbol.ref,
      parent: symbol.parent,
      endLine: symbol.endLine,
      exported: symbol.exported,
      visibility: symbol.visibility,
      static: symbol.static,
    }),
  );
  return `[\n${rows.map((row) => `  ${row}`).join(",\n")}\n]\n`;
}

function named(symbols: readonly InventorySymbol[], name: string): InventorySymbol | undefined {
  return symbols.find((symbol) => symbol.name === name);
}

/** The symbols whose table was read a second time, which must be none of them. */
function readTwice(names: readonly string[]): string[] {
  return names.filter((name, index) => names.indexOf(name) !== index);
}

describe("the symbol table of every declaration form", () => {
  it("is the committed golden table, symbol for symbol", async () => {
    const symbols = symbolsOf(everyDeclaration());
    await expect(
      goldenText(symbols),
      "the table is produced by the production path; to record a reviewed change run " +
        "`npx vitest --run -u src/inventory.test.ts` and read the diff as production code",
    ).toMatchFileSnapshot(fixture("golden", "every-declaration.symbols.json"));
  });

  it("names every declaration form the analyzer enumerates", () => {
    const symbols = symbolsOf(everyDeclaration());
    expect([...new Set(symbols.map((symbol) => symbol.kind))].sort()).toEqual([
      "class",
      "class-member",
      "enum",
      "enum-member",
      "export-alias",
      "file",
      "function",
      "interface",
      "interface-method",
      "method",
      "namespace",
      "type",
      "type-member",
      "type-parameter",
      "variable",
    ]);
  });

  it("holds each declaration form exported and not exported", () => {
    const symbols = symbolsOf(everyDeclaration());
    const forms = new Map<string, Set<boolean>>();
    for (const symbol of symbols) {
      if (symbol.parent === "" || symbol.kind === "type-parameter") {
        continue;
      }
      const held = forms.get(symbol.kind) ?? new Set<boolean>();
      held.add(symbol.exported);
      forms.set(symbol.kind, held);
    }

    for (const kind of [
      "function",
      "class",
      "interface",
      "type",
      "enum",
      "namespace",
      "variable",
    ]) {
      expect([...(forms.get(kind) ?? [])].sort(), `${kind} in both visibilities`).toEqual([
        false,
        true,
      ]);
    }
  });

  it("keys each declaration by its own position, one declaration per source site", () => {
    const symbols = symbolsOf(everyDeclaration());
    expect(symbols.map((symbol) => symbol.id)).toEqual(
      symbols.map((symbol) => positionKey(symbol.position)),
    );
    expect(new Set(symbols.map((symbol) => symbol.id)).size).toBe(symbols.length);
  });

  it("renders every reference in the grammar's canonical spelling", () => {
    const symbols = symbolsOf(everyDeclaration());
    expect(symbols.filter((symbol) => !isRef(symbol.ref)).map((symbol) => symbol.ref)).toEqual([]);
  });

  it("spells each segment of a file's path percent-encoded where the set leaves it, and keeps its position's path raw", () => {
    const analyzed = analyzeProject({
      "src/my file.ts": "export const spaced = 1;\n",
      "src/a#b.ts": "export const signed = 1;\n",
      "src/100%.ts": "export const percent = 1;\n",
      "src/date utils/[id]?.ts": "export const nested = 1;\n",
    });
    const declared = (analyzed.inventories[0]?.symbols ?? [])
      .filter((symbol) => symbol.kind !== "file")
      .map((symbol) => `${symbol.position.path} ${symbol.ref}`)
      .sort();

    expect(declared).toEqual([
      "src/100%.ts ts://./src/100%25.ts#percent",
      "src/a#b.ts ts://./src/a%23b.ts#signed",
      "src/date utils/[id]?.ts ts://./src/date%20utils/[id]%3F.ts#nested",
      "src/my file.ts ts://./src/my%20file.ts#spaced",
    ]);
  });

  it("spells a control or a whitespace character past ASCII in a file's path percent-encoded", () => {
    const analyzed = analyzeProject({
      "src/a\u0085b.ts": "export const nextLine = 1;\n",
      "src/a\u00a0b.ts": "export const noBreak = 1;\n",
      "src/a\u2028b\u3000c.ts": "export const separated = 1;\n",
      "src/a\u00a1b.ts": "export const inverted = 1;\n",
    });
    const declared = (analyzed.inventories[0]?.symbols ?? [])
      .filter((symbol) => symbol.kind !== "file")
      .map((symbol) => symbol.ref)
      .sort();

    expect(declared).toEqual([
      "ts://./src/a%C2%85b.ts#nextLine",
      "ts://./src/a%C2%A0b.ts#noBreak",
      "ts://./src/a%E2%80%A8b%E3%80%80c.ts#separated",
      "ts://./src/a\u00a1b.ts#inverted",
    ]);
    expect(declared.filter((ref) => !isRef(ref))).toEqual([]);
  });

  it("spells a member by the name the compiler holds, never by its source text", () => {
    const analyzed = analyzeProject({
      "src/keys.ts": String.raw`export class Box {
  #a = 1;
  "#a" = 2;
  "a\u0062" = 3;
  \u0063d = 4;
  'it\'s' = 5;
  "a\x20b" = 6;
  0x10 = 7;
  1.50 = 8;
  .5 = 9;
  #\u0065f = 11;
}
export interface Shape {
  '#k': number;
}
export function wrap<\u0054>(value: T): T {
  return value;
}
`,
    });
    const declared = (analyzed.inventories[0]?.symbols ?? [])
      .filter((symbol) => symbol.kind !== "file")
      .map((symbol) => `${symbol.ref} ${symbol.name}`)
      .sort();

    expect(declared).toEqual([
      "ts://./src/keys.ts#Box Box",
      "ts://./src/keys.ts#Box.#a Box.#a",
      "ts://./src/keys.ts#Box.#ef Box.#ef",
      "ts://./src/keys.ts#Box.'#a' Box.'#a'",
      "ts://./src/keys.ts#Box.'0.5' Box.'0.5'",
      "ts://./src/keys.ts#Box.'1.5' Box.'1.5'",
      "ts://./src/keys.ts#Box.'16' Box.'16'",
      "ts://./src/keys.ts#Box.'a b' Box.'a b'",
      "ts://./src/keys.ts#Box.'it\\'s' Box.'it\\'s'",
      "ts://./src/keys.ts#Box.ab Box.ab",
      "ts://./src/keys.ts#Box.cd Box.cd",
      "ts://./src/keys.ts#Shape Shape",
      "ts://./src/keys.ts#Shape.'#k' Shape.'#k'",
      "ts://./src/keys.ts#wrap wrap",
      "ts://./src/keys.ts#wrap<T> wrap<T>",
    ]);
    expect((analyzed.inventories[0]?.symbols ?? []).filter((symbol) => !isRef(symbol.ref))).toEqual(
      [],
    );
  });

  it("spells every key, a lone surrogate and a character of the unsafe set as an escape, and gives no component to a bigint key", () => {
    const analyzed = analyzeProject({
      "src/keys.ts": String.raw`export class Box {
  "\uD800" = 1;
  "\uFFFD" = 2;
  "\uD801" = 3;
  "\u001b[31mX" = 4;
  "a\u0000b" = 5;
  "c\u009bd" = 6;
  "v\u000bw" = 7;
  "t\tb" = 8;
  "l\nm" = 9;
  0b11n = 10;
}
export interface Shape {
  "\u0007": number;
  "\uDC00": number;
}
`,
    });
    const symbols = analyzed.inventories[0]?.symbols ?? [];

    expect(
      symbols
        .filter((symbol) => symbol.kind !== "file")
        .map((symbol) => symbol.ref)
        .sort(),
    ).toEqual([
      "ts://./src/keys.ts#Box",
      "ts://./src/keys.ts#Box.'\\u{1B}[31mX'",
      "ts://./src/keys.ts#Box.'\\u{D800}'",
      "ts://./src/keys.ts#Box.'\\u{D801}'",
      "ts://./src/keys.ts#Box.'a\\u{0}b'",
      "ts://./src/keys.ts#Box.'c\\u{9B}d'",
      "ts://./src/keys.ts#Box.'l\\nm'",
      "ts://./src/keys.ts#Box.'t\tb'",
      "ts://./src/keys.ts#Box.'v\\u{B}w'",
      "ts://./src/keys.ts#Box.'\uFFFD'",
      "ts://./src/keys.ts#Shape",
      "ts://./src/keys.ts#Shape.'\\u{7}'",
      "ts://./src/keys.ts#Shape.'\\u{DC00}'",
    ]);
    for (const symbol of symbols) {
      expect(symbol.ref.isWellFormed() && isRef(symbol.ref), symbol.ref).toBe(true);
      expect(
        [...`${symbol.ref} ${symbol.name}`].filter((character) => {
          const point = character.codePointAt(0) ?? 0;
          return point !== 0x09 && isUnsafe(point);
        }),
        symbol.ref,
      ).toEqual([]);
    }
  });

  it("writes no character of the unsafe set but a tab into a finding, and reports every key whatever its value holds", () => {
    const found = treeFindings({
      "box.ts": [
        "export class Box {",
        String.raw`  "\u001b[31mX" = 1;`,
        String.raw`  "a\u0000b" = 2;`,
        String.raw`  "t\tb" = 3;`,
        String.raw`  "safe\u202E.exe" = 4;`,
        String.raw`  "x\u2028y" = 5;`,
        String.raw`  "z\u200Fw" = 6;`,
        "  read(): number {",
        "    return 0;",
        "  }",
        "}",
        "",
      ].join("\n"),
      "main.ts": 'import { Box } from "./box.ts";\nconsole.log(new Box().read());\n',
    });

    expect([...found].sort()).toEqual([
      "DS1003 Box.'\\u{1B}[31mX'",
      "DS1003 Box.'a\\u{0}b'",
      "DS1003 Box.'safe\\u{202E}.exe'",
      "DS1003 Box.'t\tb'",
      "DS1003 Box.'x\\u{2028}y'",
      "DS1003 Box.'z\\u{200F}w'",
    ]);
    for (const line of found) {
      expect(
        [...line].filter((c) => c !== "\t" && isUnsafe(c.codePointAt(0) ?? 0)),
        line,
      ).toEqual([]);
    }
  });

  it("reports a string key whose text is a private name's apart from that private name", () => {
    expect(
      treeFindings({
        "box.ts": [
          "export class Box {",
          "  #a = 1;",
          '  "#a" = 2;',
          "  read(): number {",
          "    return this.#a;",
          "  }",
          "}",
          "",
        ].join("\n"),
        "main.ts": 'import { Box } from "./box.ts";\nconsole.log(new Box().read());\n',
      }),
    ).toEqual(["DS1003 Box.'#a'"]);
  });

  it("spells a computed key with its whitespace past ASCII dropped, and none whose text holds a control character", () => {
    const analyzed = analyzeProject({
      "src/keys.ts":
        'export class Keys {\n  ["a\u00a0b"]() {}\n  ["c\u0001d"]() {}\n  ["e\u3000f"]() {}\n}\nnew Keys();\n',
    });
    const members = (analyzed.inventories[0]?.symbols ?? [])
      .filter((symbol) => symbol.kind === "method")
      .map((symbol) => symbol.ref)
      .sort();

    expect(members).toEqual(['ts://./src/keys.ts#Keys.["ab"]', 'ts://./src/keys.ts#Keys.["ef"]']);
  });

  it("names the container of every declaration but a file", () => {
    const symbols = symbolsOf(everyDeclaration());
    const ids = new Set(symbols.map((symbol) => symbol.id));
    const files = new Set(symbols.filter((symbol) => symbol.kind === "file").map((s) => s.id));

    expect(symbols.filter((symbol) => symbol.parent === "").map((symbol) => symbol.id)).toEqual([
      ...files,
    ]);
    expect(
      symbols.filter((symbol) => symbol.parent !== "" && !ids.has(symbol.parent)),
      "a parent names a symbol of this inventory",
    ).toEqual([]);
  });

  it("reads one table per container, measured where the read crosses the boundary", () => {
    const analyzed = everyDeclaration();
    const symbols = symbolsOf(analyzed);
    const members = symbols.filter((symbol) =>
      ["class-member", "method", "type-member", "interface-method", "enum-member"].includes(
        symbol.kind,
      ),
    );

    // A type alias is absent because it has no symbol table of its own: its members
    // belong to the object type its declaration writes, so the declaration is what
    // carries them and no read is made for it. The class a module exports as its
    // default is named for the export, which is the name the binder holds it under.
    expect([...analyzed.tableReads.members].sort()).toEqual([
      "Event",
      "ExportedClass",
      "ExportedInterface",
      "UnexportedClass",
      "UnexportedInterface",
      "default",
    ]);
    // Three modules, three namespaces, two enums, and three classes for the static
    // members a class keeps in a second table.
    expect(analyzed.tableReads.exports.length).toBe(11);
    expect(readTwice(analyzed.tableReads.members), "one members table each").toEqual([]);
    expect(readTwice(analyzed.tableReads.exports), "one exports table each").toEqual([]);
    expect(members.length, "far more members than tables read").toBeGreaterThan(20);
  });

  it("reports the reads it made, which is one batch and the tables measured above", () => {
    const analyzed = everyDeclaration();
    const { members, exports } = analyzed.tableReads;

    expect(analyzed.inventories[0]?.cost).toEqual({
      batches: 1,
      exportTables: 6,
      memberTables: 11,
    });
    expect(
      (analyzed.inventories[0]?.cost.memberTables ?? 0) +
        (analyzed.inventories[0]?.cost.exportTables ?? 0),
      "the reported cost is the number of table reads the client boundary saw",
    ).toBe(members.length + exports.length);
  });

  it("enumerates none of the names a bare star re-export carries", () => {
    const symbols = symbolsOf(everyDeclaration());
    expect(
      symbols.filter(
        (symbol) => symbol.position.path === "src/index.ts" && symbol.name === "alsoExported",
      ),
      "a name a star re-export carries forward is the other module's declaration",
    ).toEqual([]);
  });
});

describe("a class member", () => {
  it.each([
    { member: "ExportedClass.count", visibility: "public", isStatic: true },
    { member: "ExportedClass.plain", visibility: "public", isStatic: false },
    { member: "ExportedClass.guarded", visibility: "protected", isStatic: false },
    { member: "ExportedClass.hidden", visibility: "private", isStatic: false },
    { member: "ExportedClass.tracked", visibility: "public", isStatic: false },
    { member: "ExportedClass.#frame", visibility: "private-name", isStatic: false },
    { member: "ExportedClass.size", visibility: "public", isStatic: false },
  ])("enumerates $member as $visibility", ({ member, visibility, isStatic }) => {
    const found = named(symbolsOf(everyDeclaration()), member);

    expect(found?.visibility, member).toBe(visibility);
    expect(found?.static, member).toBe(isStatic);
  });

  it("enumerates a member whose key is computed, which no symbol table holds", () => {
    const found = named(symbolsOf(everyDeclaration()), "ExportedClass.[Symbol.toStringTag]");

    expect(found?.kind).toBe("class-member");
    expect(found?.ref).toBe(
      "ts://@example/every-declaration/src/declarations.ts#ExportedClass.[Symbol.toStringTag]",
    );
  });

  it("makes one symbol of a getter and a setter of one name, spanning both", () => {
    const symbols = symbolsOf(everyDeclaration());
    const found = named(symbols, "ExportedClass.size");

    expect(symbols.filter((symbol) => symbol.name === "ExportedClass.size").length).toBe(1);
    expect(found?.position.line).toBe(41);
    expect(found?.endLine, "the record spans the setter too").toBe(47);
  });

  it("marks a static member in its reference and an instance member not at all", () => {
    const symbols = symbolsOf(everyDeclaration());
    expect(named(symbols, "ExportedClass.count")?.ref).toBe(
      "ts://@example/every-declaration/src/declarations.ts#ExportedClass.count:static",
    );
    expect(named(symbols, "ExportedClass.plain")?.ref).toBe(
      "ts://@example/every-declaration/src/declarations.ts#ExportedClass.plain",
    );
  });

  it("carries no export of its own, because a member is not a module export", () => {
    const symbols = symbolsOf(everyDeclaration());
    expect(
      symbols
        .filter((symbol) => symbol.kind === "class-member" || symbol.kind === "method")
        .every((symbol) => !symbol.exported),
      "a class member's reach outside its module is its visibility and its container's",
    ).toBe(true);
  });
});

describe("the two private facts", () => {
  it("records a private modifier and a private name as two different visibilities", () => {
    const symbols = symbolsOf(everyDeclaration());
    const visibilities = new Set<Visibility>([
      named(symbols, "ExportedClass.hidden")?.visibility ?? "public",
      named(symbols, "ExportedClass.#frame")?.visibility ?? "public",
    ]);

    expect([...visibilities].sort()).toEqual(["private", "private-name"]);
  });

  it("is the distinction the Contract's exemption classes need, class by class", () => {
    const exemptions = contractDocument("exemptions.json")["exemptions"] as {
      class: string;
      typescript_visibility?: { private: boolean; private_name: boolean };
    }[];
    const reaching = exemptions.filter((entry) => entry.typescript_visibility !== undefined);

    expect(reaching.length, "the Contract states the reach of every TypeScript class").toBe(9);
    expect(
      reaching.filter((entry) => entry.typescript_visibility?.private_name === true),
      "no class reaches a private name, so the two facts can never be collapsed",
    ).toEqual([]);
    expect(
      reaching
        .filter((entry) => entry.typescript_visibility?.private === true)
        .map((entry) => entry.class)
        .sort(),
      "the classes that reach a member by name reach a private modifier",
    ).toEqual([
      "decorator",
      "framework-lifecycle",
      "generated-file",
      "injection-container",
      "reflective-lookup",
      "serialization-contract",
      "template-field",
    ]);
  });
});

describe("a type alias that writes more than one object type", () => {
  it("enumerates each constituent's members, and no name two constituents share", () => {
    const analyzed = analyzeProject({
      "src/unit.ts":
        "export type Union = { only: number; shared: string } | { other: boolean; shared: string };\n" +
        "export type Crossed = { left: number } & { right: number };\n" +
        "export type Named = Union & { own: number };\n",
    });

    expect(
      (analyzed.inventories[0]?.symbols ?? [])
        .filter((symbol) => symbol.kind === "type-member")
        .map((symbol) => symbol.name)
        .sort(),
      "a name both constituents of Union declare is the alias's, so neither is named",
    ).toEqual(["Crossed.left", "Crossed.right", "Named.own", "Union.only", "Union.other"]);
  });
});

describe("a symbol two declarations merge", () => {
  it("keeps each member once, under the declaration that writes it", () => {
    const analyzed = analyzeProject({
      "src/base.ts": "export interface Registry {\n  base: number;\n}\n",
      "src/augment.ts":
        'import "./base.ts";\n' +
        'declare module "./base.ts" {\n  interface Registry {\n    extra: number;\n  }\n}\n',
      "src/twice.ts":
        "export interface Twice {\n  first: number;\n}\nexport interface Twice {\n  second: number;\n}\n",
    });

    expect(
      (analyzed.inventories[0]?.symbols ?? [])
        .filter((symbol) => symbol.kind === "type-member")
        .map((symbol) => `${symbol.ref} ${symbol.position.path}:${String(symbol.position.line)}`)
        .sort(),
    ).toEqual([
      "ts://./src/augment.ts#'./base.ts'.Registry.extra src/augment.ts:4",
      "ts://./src/base.ts#Registry.base src/base.ts:2",
      "ts://./src/twice.ts#Twice.first src/twice.ts:2",
      "ts://./src/twice.ts#Twice.second src/twice.ts:5",
    ]);
  });
});

describe("a parenthesized type under a type alias", () => {
  it("declares the members its own constituents declare, the parentheses aside", () => {
    const analyzed = analyzeProject({
      "src/unit.ts":
        "export type Frame = ({ inset: number }) | { outset: number };\n" +
        "export type Layout = ({ gap: number } | { width: number }) & { edge: number };\n" +
        "export type Bezel = (({ depth: number }));\n",
    });

    expect(
      (analyzed.inventories[0]?.symbols ?? [])
        .filter((symbol) => symbol.kind === "type-member")
        .map((symbol) => symbol.name)
        .sort(),
    ).toEqual([
      "Bezel.depth",
      "Frame.inset",
      "Frame.outset",
      "Layout.edge",
      "Layout.gap",
      "Layout.width",
    ]);
  });
});

describe("the files the inventory reads", () => {
  it("names no compiler library file and no file of a dependency directory", () => {
    const analyzed = analyzeProject({
      "package.json":
        '{\n  "name": "@example/holder",\n  "private": true,\n  "version": "1.0.0"\n}\n',
      "node_modules/@example/dep/package.json":
        '{\n  "name": "@example/dep",\n  "version": "1.0.0",\n  "types": "./index.d.ts"\n}\n',
      "node_modules/@example/dep/index.d.ts": "export interface Dependency {\n  seq: number;\n}\n",
      "src/unit.ts":
        'import type { Dependency } from "@example/dep";\n\nexport const held: Dependency = { seq: 0 };\n',
    });
    const held = analyzed.inventories[0];

    expect(
      analyzed.programFiles.some((file) => /lib\..*\.d\.ts$/u.test(file)),
      "the program holds the compiler's own library files",
    ).toBe(true);
    expect(
      analyzed.programFiles.some((file) => file.includes("/node_modules/")),
      "the program holds the dependency the source imports",
    ).toBe(true);
    expect([...new Set(held?.symbols.map((symbol) => symbol.position.path))]).toEqual([
      "src/unit.ts",
    ]);
    expect(held?.symbols.map((symbol) => symbol.name)).toEqual(["src/unit.ts", "held"]);
  });

  it("scopes each file by the nearest manifest that names a package", () => {
    const analyzed = analyzeProject({
      "package.json":
        '{\n  "name": "@example/outer",\n  "private": true,\n  "version": "1.0.0"\n}\n',
      "src/outer.ts": "export const outer = 0;\n",
      "inner/package.json":
        '{\n  "name": "@example/inner",\n  "private": true,\n  "version": "1.0.0"\n}\n',
      "inner/src/inner.ts": "export const inner = 0;\n",
    });

    expect(analyzed.inventories[0]?.symbols.map((symbol) => symbol.ref).sort()).toEqual([
      "ts://@example/inner/src/inner.ts#",
      "ts://@example/inner/src/inner.ts#inner",
      "ts://@example/outer/src/outer.ts#",
      "ts://@example/outer/src/outer.ts#outer",
    ]);
  });

  it("scopes a file by the target root where no manifest above it names a package", () => {
    const analyzed = analyzeProject({ "src/unit.ts": "export const held = 0;\n" });

    expect(analyzed.inventories[0]?.symbols.map((symbol) => symbol.ref)).toEqual([
      "ts://./src/unit.ts#",
      "ts://./src/unit.ts#held",
    ]);
  });
});

/**
 * Two records of one run, declared and never constructed: the function below is
 * never called, and the compiler is where its assertion is made.
 */
declare const oneProject: InventorySymbol;
declare const anotherProject: InventorySymbol;

/**
 * A record carries the rendered position and no handle, so a comparison across two
 * projects has nothing of either project's program to key on. Giving a record a
 * handle, or keying the comparison on one, is an error of its own here.
 */
function crossProjectComparison(): boolean {
  // @ts-expect-error a declaration of the inventory carries no handle to compare
  return oneProject.handle === anotherProject.handle;
}

describe("one declaration in two projects", () => {
  it("is compared on the rendered position, which is the only identifier it carries", () => {
    expect(typeof crossProjectComparison).toBe("function");
  });

  it("is one key, because the comparison is on the rendered position", () => {
    const analyzed = analyzeRoot(fixture("projects", "two-projects"));
    const [app, core] = analyzed.inventories;
    const shared = (inventory: (typeof analyzed.inventories)[number] | undefined): string[] =>
      (inventory?.symbols ?? [])
        .filter((symbol) => symbol.position.path === "core/catalog.ts")
        .map((symbol) => `${symbol.id} ${symbol.ref}`);

    expect(analyzed.inventories.length, "the fixture holds two projects").toBe(2);
    expect(shared(app).length, "the referencing project builds the shared file too").toBe(3);
    expect(shared(app)).toEqual(shared(core));
  });
});

describe("a parameter property", () => {
  const FILES = {
    "package.json": '{ "name": "@example/box", "private": true, "type": "module" }\n',
    "src/box.ts": [
      "export class Box {",
      "  constructor(",
      "    private readonly label: string,",
      "    count: number,",
      "  ) {",
      "    console.log(count);",
      "  }",
      "}",
      "",
    ].join("\n"),
  };

  /** The class members of the project, with the class's member table answered or not. */
  function members(answered: boolean): string[] {
    const root = writeProject(FILES);
    const host = nodeHost();
    const engine = openEngine({ collectTiming: false });
    try {
      const configFiles = targetConfigFiles(
        discoverProjects(engine, host, scopeForDir(host, root)),
      );
      const { projects } = runSession(engine, configFiles, (project) =>
        inventory(
          answered
            ? project
            : { ...project, queries: { ...project.queries, membersOf: () => UNANSWERED } },
          host,
          root,
        ),
      );
      return (projects[0]?.symbols ?? [])
        .filter((symbol) => symbol.kind === "class-member")
        .map((symbol) => `${symbol.ref} ${symbol.visibility} ${String(symbol.position.line)}`);
    } finally {
      engine.close();
      rmSync(root, { recursive: true, force: true });
    }
  }

  it.each([true, false])(
    "declares a class member at its name, a plain parameter none, with the member table answered: %s",
    (answered) => {
      expect(members(answered)).toEqual(["ts://@example/box/src/box.ts#Box.label private 3"]);
    },
  );
});
