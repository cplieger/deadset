import { rmSync } from "node:fs";
import { join } from "node:path";
import { isClassDeclaration } from "@typescript/native/ast";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../bin/node-host.ts";
import { targetConfigFiles, TSCONFIG, writeProject } from "../__test-helpers__/projects.ts";
import { treeFindings } from "../__test-helpers__/tree-findings.ts";
import { discoverProjects } from "./load/discover.ts";
import { isPrivateMember, keyName, writtenKey } from "./property-keys.ts";
import { must } from "./query.ts";
import { scopeForDir } from "./scope.ts";
import { openEngine } from "./session.ts";
import { runSession } from "../__test-helpers__/session.ts";

/** A package whose declared class carries a private member, as a declaration file emits one. */
const BASE = {
  "node_modules/base/package.json": JSON.stringify({ name: "base", types: "index.d.ts" }),
  "node_modules/base/index.d.ts": "export declare class Base {\n  #private;\n  shown: number;\n}\n",
};

/** The findings of a tree entered at a `main.ts` of these lines. */
function findings(main: readonly string[]): readonly string[] {
  return treeFindings({ "main.ts": main.join("\n"), ...BASE });
}

describe("the key a checker property is reached by", () => {
  it("is none for a private member, and a string key's own text for a string key", () => {
    const root = writeProject({
      "tsconfig.json": TSCONFIG,
      "keys.ts": [
        "export class Keys {",
        "  #x = 1;",
        '  "#x" = 2;',
        '  "__y" = 3;',
        '  "__#1@#z" = 4;',
        "  w = 5;",
        "}",
        "",
      ].join("\n"),
    });
    onTestFinished(() => {
      rmSync(root, { recursive: true, force: true });
    });
    const engine = openEngine({ collectTiming: false });
    const host = nodeHost();
    const configFiles = targetConfigFiles(discoverProjects(engine, host, scopeForDir(host, root)));
    const { projects } = runSession(engine, configFiles, (project) => {
      const [declaration] = project.program.getSourceFile(join(root, "keys.ts"))?.statements ?? [];
      const name =
        declaration !== undefined && isClassDeclaration(declaration) ? declaration.name : undefined;
      const [keys] = name === undefined ? [] : project.symbolsAt([project.handle(name)]).map(must);
      const type = keys === undefined ? undefined : must(project.queries.declaredTypeOf(keys));
      return (type === undefined ? [] : must(project.queries.propertiesOf(type))).map(
        (property) => ({
          name: property.name,
          private: isPrivateMember(property),
          key: keyName(property),
          written: writtenKey(property.name) === property.escapedName,
        }),
      );
    });

    expect(projects).toEqual([
      [
        { name: "#x", private: true, key: undefined, written: false },
        { name: "#x", private: false, key: "#x", written: true },
        { name: "__y", private: false, key: "__y", written: true },
        { name: "__#1@#z", private: false, key: "__#1@#z", written: true },
        { name: "w", private: false, key: "w", written: true },
      ],
    ]);
  });
});

describe("a private member and a string key of its text", () => {
  it("are two members to a destructuring, which reads the string key", () => {
    expect(
      findings([
        "class C {",
        '  "#x" = 1;',
        "  #x = 2;",
        "  read(): number {",
        "    return this.#x;",
        "  }",
        "}",
        "const c = new C();",
        'const { "#x": v } = c;',
        "console.log(v, c.read());",
      ]),
    ).toEqual([]);
  });

  it("are two members to a key comparison, which reads no private member", () => {
    expect(
      findings([
        "class C {",
        '  "#x" = 1;',
        "  #x = 2;",
        "}",
        "declare const key: keyof C;",
        'if (key === "#x") {',
        "  console.log(new C());",
        "}",
      ]),
    ).toEqual(["DS1003 C.#x"]);
  });

  it("are two members to an override, since no member overrides a private one", () => {
    expect(
      findings([
        'import { Base } from "base";',
        "class D extends Base {",
        '  "#private" = 1;',
        "  other = 2;",
        "}",
        "export const shown = new D().shown;",
      ]),
    ).toEqual(["DS1003 D.'#private'", "DS1003 D.other"]);
  });
});
