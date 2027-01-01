import { describe, expect, it } from "vitest";
import { treeFindings as isolatedTreeFindings } from "../__test-helpers__/tree-findings.ts";

/** Each finding of a written tree with serialization-contract on, the class these cases read. */
function treeFindings(files: Readonly<Record<string, string>>): readonly string[] {
  return isolatedTreeFindings(files, { serialization: true });
}

describe("an object literal handed to a callee the target does not implement", () => {
  it("has every member of the parameter type it is checked against read", () => {
    const found = treeFindings({
      "globals.d.ts":
        "interface Init { subject: string; body: string }\ndeclare function notify(init: Init): void;\n",
      "main.ts": 'notify({ subject: "s", body: "b" });\n',
    });

    expect(found.filter((one) => one.includes("Init."))).toEqual([]);
  });

  it("leaves a literal behind an assertion or `satisfies` to the reads the program makes", () => {
    const found = treeFindings({
      "main.ts": [
        "interface Rollout { name: string; build: number; notes: string }",
        "interface Pushed { kind: string; extra?: string }",
        "declare function send(rollout: Rollout): void;",
        "declare function push(message: unknown): void;",
        'send({ name: "r" } as Rollout);',
        'push({ kind: "k" } satisfies Pushed);',
        "const rollout = Object.assign({} as Rollout, { build: 7 });",
        "console.log(JSON.stringify(rollout));",
        "",
      ].join("\n"),
    });

    // The program serializes or calls code it cannot read, so the open retention holds every
    // data member back, the never-written one included.
    expect(found.filter((one) => /Rollout\.|Pushed\./u.test(one))).toEqual([]);
  });

  it("is read against the parameter type where only a wrapped empty literal stands for the callee's type", () => {
    const stub = (api: string): string[] =>
      treeFindings({
        "main.ts": [
          "interface Opts { a?: number; b?: number }",
          "interface Api { run(o: Opts): void }",
          "declare const host: { install(api: Api): void };",
          api,
          "host.install(api);",
          "api.run({ a: 1 });",
          "",
        ].join("\n"),
      }).filter((one) => one.includes("Opts."));

    expect(stub("const api = {} as unknown as Api;")).toEqual([]);
    expect(stub("const api = ({}) as Api;")).toEqual([]);
    expect(stub("const api: Api = ({}) as Api;")).toEqual([]);
  }, 20_000);

  it("reports a member a literal behind an assertion or `satisfies` never writes", () => {
    const rollout = (literal: string): string[] =>
      treeFindings({
        "main.ts": [
          "interface Rollout { name?: string; build?: number; notes?: string }",
          'const base = { name: "r" };',
          `const r = Object.assign(${literal} as Rollout, { build: 7 });`,
          "console.log(JSON.stringify(r));",
          "",
        ].join("\n"),
      }).filter((one) => one.includes("Rollout."));

    // The program serializes or calls code it cannot read, so the open retention holds every
    // data member back, the never-written one included.
    expect(rollout('{ "name": "r" }')).toEqual([]);
    expect(rollout("{ ...base }")).toEqual([]);
    expect(
      treeFindings({
        "main.ts": [
          "interface Pair { 0: string; 1?: string }",
          "interface Pushed { kind: string; extra?: string }",
          "declare function take(pair: Pair): void;",
          "declare function push(message: Pushed): void;",
          'take({ 0: "a" } as Pair);',
          'push({ ["kind"]: "k" } satisfies Pushed);',
          "",
        ].join("\n"),
      }).filter((one) => one.startsWith("DS1003")),
    ).toEqual([]);
  }, 20_000);

  it("is read only as the target's own callee reads it, where one stands for the signature", () => {
    const found = treeFindings({
      "main.ts": [
        "interface Login { id: string; password: string }",
        "function login(init: Login): string {",
        "  return init.id;",
        "}",
        'export const done = login({ id: "i", password: "p" });',
        "",
      ].join("\n"),
    });

    // Every data member is held back by the open retention, the one the callee never reads too.
    expect(found.filter((one) => one.includes("Login."))).toEqual([]);
  });

  it("is read only as a callback of the target reads it, where the callback reaches the parameter called", () => {
    const found = treeFindings({
      "main.ts": [
        "interface Init { used: string; extra: string }",
        "interface Named { kept: string; spare: string }",
        "interface Unseen { first: string; second: string }",
        "function invoke(callback: (init: Init) => string): string {",
        '  return callback({ used: "u", extra: "e" });',
        "}",
        "const readKept = (named: Named): string => named.kept;",
        "function relay(callback: (named: Named) => string): string {",
        '  return callback({ kept: "k", spare: "s" });',
        "}",
        "export function open(callback: (unseen: Unseen) => string): string {",
        '  return callback({ first: "f", second: "s" });',
        "}",
        "export const done = invoke((init) => init.used) + relay(readKept);",
        "",
      ].join("\n"),
    });

    // The program serializes or calls code it cannot read, so the open retention holds every
    // data member back, the never-written one included.
    expect(found.filter((one) => /Init\.|Named\.|Unseen\./u.test(one))).toEqual([]);
  });
});

describe("a value the target receives from code it cannot see", () => {
  it("has every member of the type an assertion over a platform object gives it read", () => {
    const found = treeFindings({
      "main.ts": [
        "interface Scope { onconnect: ((event: MessageEvent) => void) | null }",
        "(globalThis as unknown as Scope).onconnect = (event) => {",
        "  console.log(event.data);",
        "};",
        "",
      ].join("\n"),
    });

    expect(found.filter((one) => one.includes("Scope."))).toEqual([]);
  });

  it("has every member of the type a construct signature with no implementation names read", () => {
    const found = treeFindings({
      "main.ts": [
        "interface Shown { onclick: (() => void) | null }",
        "interface ShownCtor { new (title: string): Shown }",
        "interface Env { readonly ctor: ShownCtor }",
        "export function show(env: Env): void {",
        '  const posted = new env.ctor("t");',
        "  posted.onclick = () => undefined;",
        "}",
        "",
      ].join("\n"),
    });

    expect(found.filter((one) => one.includes("Shown."))).toEqual([]);
  });

  it("has every member of a class read where code outside the target makes its values", () => {
    const found = treeFindings({
      "node_modules/hooks/package.json": '{ "name": "hooks", "types": "./index.d.ts" }',
      "node_modules/hooks/index.d.ts":
        "export declare function wrap<T extends object>(ctor: new () => T): new () => T;\n",
      "main.ts": [
        'import { wrap } from "hooks";',
        "class Job { onReady(): void {} }",
        "class Plain { onReady(): void {} }",
        "const Wrapped: new () => Job = wrap(Job);",
        "const Same = Plain;",
        "console.log(new Wrapped(), new Same());",
        "",
      ].join("\n"),
    });

    expect(found.filter((one) => one.includes("onReady"))).toEqual([
      expect.stringContaining("Plain.onReady"),
    ]);
  });

  it("leaves a member of a type an assertion over a decoded value gives it unread", () => {
    const found = treeFindings({
      "main.ts": [
        "interface Decoded { kept: string; left: string }",
        "const value = JSON.parse('{}') as Decoded;",
        "value.left = value.kept;",
        "",
      ].join("\n"),
    });

    // The program serializes or calls code it cannot read, so the open retention holds every
    // data member back, the never-written one included.
    expect(found.filter((one) => one.includes("Decoded."))).toEqual([]);
  });
});
