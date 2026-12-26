import type { SourceFile } from "@typescript/native/ast";
import { afterAll, describe, expect, it } from "vitest";
import { nodeHost } from "../bin/node-host.ts";
import { componentLayer, mapperManifest, withContentMappers } from "./component-layer.ts";
import type { Host } from "./host.ts";
import { openEngine } from "./session.ts";

const MAPPERS = [{ package: "m", extensions: [".vue"] }];
const engine = openEngine({ collectTiming: false });
afterAll(() => {
  engine.close();
});
const parse = (text: string): SourceFile => engine.parseSourceFile("/configuration.json", text);
const edited = (text: string): string => withContentMappers(text, MAPPERS, parse);

describe("the component layer", () => {
  it("writes the mappers first, on the first line, where the configuration has none", () => {
    expect(edited('{\n  "include": ["src"]\n}\n')).toBe(
      '{"contentMappers":[{"package":"m","extensions":[".vue"]}],\n  "include": ["src"]\n}\n',
    );
    expect(edited("// a comment\n{}")).toBe(
      '// a comment\n{"contentMappers":[{"package":"m","extensions":[".vue"]}]}',
    );
  });

  it("replaces the mappers a configuration declares, comments and nesting skipped", () => {
    const text = [
      "{",
      '  /* "contentMappers": "in a comment" */',
      '  "compilerOptions": { "contentMappers": [] },',
      '  "contentMappers": [{ "package": "theirs", "extensions": [".svelte"] }], // own',
      '  "include": ["src"],',
      "}",
    ].join("\n");
    expect(edited(text)).toBe(
      [
        "{",
        '  /* "contentMappers": "in a comment" */',
        '  "compilerOptions": { "contentMappers": [] },',
        '  "contentMappers": [{"package":"m","extensions":[".vue"]}], // own',
        '  "include": ["src"],',
        "}",
      ].join("\n"),
    );
  });

  it("reads past a comment on a later line, and a block comment that opens with its own solidus", () => {
    expect(edited('{\n  "a": 1, // note\n  "contentMappers": []\n}')).toBe(
      '{\n  "a": 1, // note\n  "contentMappers": [{"package":"m","extensions":[".vue"]}]\n}',
    );
    expect(edited('{ /*/ "contentMappers": 1 */ "include": [] }')).toBe(
      '{"contentMappers":[{"package":"m","extensions":[".vue"]}], /*/ "contentMappers": 1 */ "include": [] }',
    );
  });

  it("reads a key whose string escapes a quote", () => {
    expect(edited('{ "say \\"hi\\"": 1, "contentMappers": 2 }')).toBe(
      '{ "say \\"hi\\"": 1, "contentMappers": [{"package":"m","extensions":[".vue"]}] }',
    );
  });

  it("reads past a bare value, and replaces one the mappers member holds", () => {
    expect(edited('{ "strict": true, "contentMappers": null, "include": [] }')).toBe(
      '{ "strict": true, "contentMappers": [{"package":"m","extensions":[".vue"]}], "include": [] }',
    );
  });

  it("reads past a nested value whose strings hold brackets and comment openers", () => {
    const text = '{ "compilerOptions": { "paths": { "a/*": ["}"] } }, "contentMappers": [] }';
    expect(edited(text)).toBe(
      '{ "compilerOptions": { "paths": { "a/*": ["}"] } }, "contentMappers": [{"package":"m","extensions":[".vue"]}] }',
    );
  });

  it("writes the mappers first where the text ends inside a comment or a string", () => {
    const written = '{"contentMappers":[{"package":"m","extensions":[".vue"]}],';
    expect(edited('{ "include": [] // trailing')).toBe(`${written} "include": [] // trailing`);
    expect(edited("{ /* open")).toBe(`${written.slice(0, -1)} /* open`);
    expect(edited('{"include')).toBe(`${written}"include`);
  });

  it("replaces the member however its name is spelled, and every one of several", () => {
    const own = '[{"package":"m","extensions":[".vue"]}]';
    for (const name of [
      '"content\\u004dappers"',
      "'contentMappers'",
      "contentMappers",
      "content\\u004dappers",
    ]) {
      expect(edited(`{ "a": '}', ${name}: [{ "package": "theirs" }] }`)).toBe(
        `{ "a": '}', ${name}: ${own} }`,
      );
    }
    expect(
      edited('{ "contentMappers": [], "a": 1, "contentMappers": [{ "package": "theirs" }] }'),
    ).toBe(`{ "contentMappers": ${own}, "a": 1, "contentMappers": ${own} }`);
  });

  it("keeps the number of every line after a value that spans several", () => {
    expect(edited('{\n  "contentMappers": [\n    { "package": "theirs" }\n  ],\n  "a": 1\n}')).toBe(
      '{\n  "contentMappers": [{"package":"m","extensions":[".vue"]}]\n\n,\n  "a": 1\n}',
    );
  });

  it("names the line of a member it refuses", () => {
    expect(() => edited('{\n  "a": 1,\n  ["contentMappers"]: []\n}')).toThrow("line 3 holds");
  });

  it("refuses a configuration the compiler could read another member out of", () => {
    for (const text of [
      '[{ "contentMappers": [] }]',
      '{ "a": 1 } { "contentMappers": [] }',
      '{ ["contentMappers"]: [] }',
      "{ [`contentMappers`]: [] }",
      "{ contentMappers }",
      '{ ...{ "contentMappers": [] } }',
      "[]",
      '"contentMappers"',
    ]) {
      expect(() => edited(text)).toThrow("holds something other than");
    }
  });

  it("leaves a configuration that holds nothing as it is", () => {
    expect(edited("")).toBe("");
    expect(edited("// nothing\n")).toBe("// nothing\n");
  });

  it("gives every configuration named the mappers and links the mapper's package beside it", () => {
    const host: Host = { ...nodeHost(), readFile: (path) => `{"files":[${JSON.stringify(path)}]}` };
    expect(
      componentLayer(
        host,
        ["/r/tsconfig.json", "/r/a/tsconfig.json"],
        {
          extensions: [".vue"],
          packageDirectory: "/tmp/m",
        },
        parse,
      ),
    ).toEqual({
      kind: "layer",
      files: {
        "/r/tsconfig.json":
          '{"contentMappers":[{"package":"deadset-ts-component-files","extensions":[".vue"]}],"files":["/r/tsconfig.json"]}',
        "/r/a/tsconfig.json":
          '{"contentMappers":[{"package":"deadset-ts-component-files","extensions":[".vue"]}],"files":["/r/a/tsconfig.json"]}',
      },
      symlinks: {
        "/r/node_modules/deadset-ts-component-files": { target: "/tmp/m", host: true },
        "/r/a/node_modules/deadset-ts-component-files": { target: "/tmp/m", host: true },
      },
    });
  });

  it("gives every configuration named no mapper, and links nothing, where no mapper is given", () => {
    const host: Host = {
      ...nodeHost(),
      readFile: () => '{"contentMappers":[{"package":"theirs"}]}',
    };
    expect(componentLayer(host, ["/r/tsconfig.json"], undefined, parse)).toEqual({
      kind: "layer",
      files: { "/r/tsconfig.json": '{"contentMappers":[]}' },
      symlinks: {},
    });
  });

  it("declares the mapper's command in the manifest the compiler reads", () => {
    expect(JSON.parse(mapperManifest(["/bin/node", "/p/mapper.js"]))).toEqual({
      name: "deadset-ts-component-files",
      version: "0.0.0",
      private: true,
      typescript: { contentMapper: { exec: ["/bin/node", "/p/mapper.js"] } },
    });
  });
});
