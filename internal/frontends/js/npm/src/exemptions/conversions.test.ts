import { describe, expect, it } from "vitest";
import { fatesOf, type Fate } from "../../__test-helpers__/conversions.ts";

/** One program and what a run says of each conversion method it declares. */
interface Case {
  readonly title: string;
  readonly main: readonly string[];
  readonly others?: Readonly<Record<string, string>>;
  readonly methods: Readonly<Record<string, Fate>>;
}

/** A package of functions whose code the analysis does not hold. */
const OUTSIDE = {
  "node_modules/@example/sink/package.json":
    '{"name":"@example/sink","version":"0.0.0","types":"./index.d.ts"}',
  "node_modules/@example/sink/index.d.ts":
    "export declare function hold(first: unknown, second: { id: number }): void;\nexport declare function place(value: { id: number }): void;\nexport declare function store(value: { id: number }): void;\nexport declare function store(value: unknown, slot: number): void;\n",
};

/**
 * Each program was run as well: every method its run called is `used` or `possible` here,
 * but where code outside the analysis gets a value under its own type, which the rule
 * takes at its word.
 */
const CASES: readonly Case[] = [
  ...(
    [
      ["a template", "out.push(`${new A()}`);", "used"],
      ["a sum with a text", 'out.push("x" + new A());', "used"],
      ["a text it is added to", 'let text = "x"; text += new A(); out.push(text);', "used"],
      ["String", "out.push(String(new A()));", "used"],
      ["a join of the array that holds it", 'out.push([new A()].join(","));', "used"],
      ["a sort of the array that holds it", "out.push([new A(), new A()].sort().length);", "used"],
      ["a method of the array that holds it", "out.push([[new A()]].toString());", "used"],
      ["a comparison", "out.push(new A() < new A());", "used"],
      ["a member of what holds it", "const box = { v: new A() }; out.push(`${box.v}`);", "used"],
      [
        "a text of what `unknown` types",
        "const text = (v: unknown): string => `${v}`; out.push(text(new A()));",
        "used",
      ],
      [
        "an interface",
        "interface Named { toString(): string } const n: Named = new A(); out.push(`${n}`);",
        "used",
      ],
      [
        "a base class",
        'class B {} class D extends B { override toString(): string { return ""; } } const b: B = new D(); out.push(`${b}`, new A());',
        "possible",
      ],
      [
        "a tag that takes it",
        "const tag = (_s: TemplateStringsArray, ...v: unknown[]): number => v.length; out.push(tag`${new A()}`);",
        "possible",
      ],
      ["a throw", "try { throw new A(); } catch { out.push(1); }", "possible"],
      ["`any`", "const bag: any[] = []; bag.push(new A()); out.push(bag.length);", "possible"],
      [
        "an assertion to `object`",
        "const o = new A() as object; out.push(o === null);",
        "possible",
      ],
      ["`typeof`", "out.push(typeof new A());", "dead"],
      ["a read of another member", "out.push(new A().n);", "dead"],
      [
        "a function that only tests it",
        'const is = (v: unknown): boolean => typeof v === "string" || v instanceof Date; out.push(is(new A()));',
        "dead",
      ],
      [
        "a map that only holds it",
        'const m = new Map([["k", new A()]]); out.push(m.size);',
        "dead",
      ],
      [
        "a function of its own type",
        "const n = (a: A): number => a.n; out.push(n(new A()));",
        "dead",
      ],
      ["a serializer, which makes no text", "out.push(JSON.stringify(new A()));", "dead"],
    ] as const
  ).map(([title, line, fate]): Case => ({
    title: `a text: ${title}`,
    main: [
      "const out: unknown[] = [];",
      'class A { n = 1; toString(): string { return "a"; } }',
      line,
      "console.log(out.length);",
    ],
    methods:
      title === "a base class"
        ? { "A.toString": fate, "D.toString": "used" }
        : { "A.toString": fate },
    ...(title === "an interface"
      ? { methods: { "A.toString": fate, "Named.toString": "used" } }
      : {}),
  })),
  {
    title: "a shape of the walk",
    main: [
      "class Odd {",
      "  id = 1;",
      "  get toJSON(): () => number {",
      "    return () => this.id;",
      "  }",
      "  get label(): string {",
      '    return "odd";',
      "  }",
      "}",
      "console.log(JSON.stringify(new Odd()));",
      "export interface Shape {",
      "  id: number;",
      "  get toJSON(): () => number;",
      "}",
      "export const shape: Shape = {",
      "  id: 1,",
      "  get toJSON() {",
      "    return () => 2;",
      "  },",
      "};",
      "console.log(JSON.stringify(shape));",
    ],
    methods: { "Odd.toJSON": "used", "Shape.toJSON": "used" },
  },
  {
    title: "a shape of the walk (2)",
    main: [
      "class Mark { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "console.log(new Mark());",
      "class Sent { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "function send(value: unknown): string {",
      "  return JSON.stringify(value);",
      "}",
      "console.log(send.call(undefined, new Sent()));",
    ],
    others: {
      "merged.ts":
        'export {};\ndeclare global {\n  interface Console {\n    log(value: { id: number }, tag: "typed"): void;\n  }\n  interface CallableFunction {\n    call(this: Function, thisArg: unknown, tag: "x"): void;\n  }\n}\n',
    },
    methods: { "Mark.toJSON": "used", "Sent.toJSON": "used" },
  },
  {
    title: "a shape of the walk (3)",
    main: [
      "class Mark { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "console.log(new Mark());",
      "class Sent { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "function send(value: unknown): string {",
      "  return JSON.stringify(value);",
      "}",
      "console.log(send.call(undefined, new Sent()));",
    ],
    others: {
      "tsconfig.json":
        '{"compilerOptions":{"strict":true,"target":"ESNext","module":"NodeNext","moduleResolution":"nodenext","moduleDetection":"legacy","noEmit":true},"include":["**/*.ts"]}',
      "merged.ts":
        'interface Console {\n  log(value: { id: number }, tag: "typed"): void;\n}\ninterface CallableFunction {\n  call(this: Function, thisArg: unknown, tag: "x"): void;\n}\n',
    },
    methods: { "Mark.toJSON": "used", "Sent.toJSON": "used" },
  },
  {
    title: "a shape of the walk (4)",
    main: [
      "class Mapped { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "function unbox<T>(boxes: { [K in keyof T]: { v: T[K] } }): T {",
      "  return Object.fromEntries(",
      "    Object.entries(boxes).map(([k, b]) => [k, (b as { v: unknown }).v]),",
      "  ) as T;",
      "}",
      "const unboxed = unbox({ held: { v: new Mapped() } });",
      "console.log(JSON.stringify(unboxed));",
      "class InFunction { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "function local() {",
      "  class Local { toJSON(): unknown { return 0; }",
      "    held = new InFunction();",
      "  }",
      "  return new Local();",
      "}",
      "console.log(JSON.stringify(local()));",
      "class InExpression { toJSON(): unknown { return 0; }",
      "  id = 1;",
      "}",
      "const Anonymous = class {",
      "  held = new InExpression();",
      "};",
      "console.log(JSON.stringify(new Anonymous()));",
    ],
    methods: {
      "Mapped.toJSON": "used",
      "InFunction.toJSON": "used",
      "InExpression.toJSON": "used",
    },
  },
  {
    title:
      "reads `this` typed unknown in a nested function expression as open, which holds back every class",
    main: [
      "class Deferred { toJSON(): unknown { return 0; }",
      "  value = 0;",
      "  later(): () => string {",
      "    return function (this: unknown): string {",
      "      return JSON.stringify(this);",
      "    };",
      "  }",
      "}",
      "new Deferred().later();",
    ],
    methods: { "Deferred.toJSON": "dead" },
  },
  {
    title:
      "reads each type an assertion names, whose members are held where the program writes them",
    main: [
      "interface Small { toJSON?(): unknown; tiny: string }",
      "interface Other { toJSON?(): unknown; ghost: string; unset?: string }",
      'const small: Small = { tiny: "s" };',
      'const other: Other = { ghost: "g" };',
      "console.log(JSON.stringify(small as unknown as Other), other.unset);",
    ],
    methods: { "Small.toJSON": "used", "Other.toJSON": "used" },
  },
  {
    title: "where a function hands it on to a serializer",
    main: [
      'class Message { toJSON(): unknown { return 0; } text = ""; toString(): string { return ""; } }',
      "function send(value: unknown): void { JSON.stringify(value); }",
      "send(new Message());",
    ],
    methods: { "Message.toJSON": "used", "Message.toString": "dead" },
  },
  {
    title: "where a function hands its parameter to a serializer and then out of the analysis",
    main: [
      'class Note { toJSON(): unknown { return 0; } text = ""; toString(): string { return ""; } }',
      "function emit(value: unknown): void { JSON.stringify(value); console.log(value); }",
      "emit(new Note());",
    ],
    methods: { "Note.toJSON": "used", "Note.toString": "used" },
  },
  {
    title: "a class a serializer is given",
    main: [
      'class Ticket { id = 1; toJSON(): number { return 1; } toString(): string { return ""; } }',
      "JSON.stringify(new Ticket());",
    ],
    methods: { "Ticket.toJSON": "used", "Ticket.toString": "dead" },
  },
  {
    title: "an interface a serialized value is typed by",
    main: [
      "interface Shape { side: number; describe(): string; toJSON(): unknown; toString(): string }",
      "declare const shape: Shape;",
      "JSON.stringify(shape);",
      "shape.side = 1;",
    ],
    methods: { "Shape.toJSON": "used", "Shape.toString": "dead" },
  },
  {
    title:
      "reads `this` in an arrow function an object literal's property holds as the enclosing method's",
    main: [
      "class Box { toJSON(): unknown { return 0; }",
      "  size = 1;",
      "  wrap(): { run: () => string } {",
      "    return { run: () => JSON.stringify(this) };",
      "  }",
      "}",
      "new Box().wrap().run();",
    ],
    methods: { "Box.toJSON": "used" },
  },
  {
    title:
      "binds each argument to the parameter at its position, and every one from a rest parameter's on",
    main: [
      "class First { toJSON(): unknown { return 0; } id = 1; }",
      "class Second { toJSON(): unknown { return 0; } id = 1; }",
      "class Third { toJSON(): unknown { return 0; } id = 1; }",
      "class Fourth { toJSON(): unknown { return 0; } id = 1; }",
      "function deliver(first: object, value: unknown): void { JSON.stringify(value); }",
      "function deliverAll(first: object, ...values: unknown[]): void { JSON.stringify(values); }",
      "deliver(new First(), new Second());",
      "deliverAll(new Third(), new Fourth());",
    ],
    methods: {
      "First.toJSON": "dead",
      "Second.toJSON": "used",
      "Third.toJSON": "dead",
      "Fourth.toJSON": "used",
    },
  },
  {
    title: "a typed rest parameter's type reaches, and the class an argument it types is",
    main: [
      "interface Sized { toJSON?(): unknown; size: number }",
      "class Crate { toJSON(): unknown { return 0; } size = 1; }",
      "function pack(...items: Sized[]): void { JSON.stringify(items); }",
      "pack(new Crate(), { size: 2 });",
    ],
    methods: { "Sized.toJSON": "used", "Crate.toJSON": "used" },
  },
  {
    title: "settles a function that hands its parameter on to one declared after it",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function outer(value: unknown): void { inner(value); }",
      "function inner(value: unknown): void { JSON.stringify(value); }",
      "outer(new Parcel());",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "settles a function that hands its parameter on through a conditional and an object spread",
    main: [
      "class Branch { toJSON(): unknown { return 0; } id = 1; }",
      "class Spread { toJSON(): unknown { return 0; } id = 1; }",
      "function sink(value: unknown): void { JSON.stringify(value); }",
      "function branch(value: unknown, flag: boolean): void { sink(flag ? value : 0); }",
      "function spread(value: any): void { sink({ ...value }); }",
      "branch(new Branch(), true);",
      "spread(new Spread());",
    ],
    methods: { "Branch.toJSON": "used", "Spread.toJSON": "used" },
  },
  {
    title: "a function hands on, though another of its unknown parameters goes nowhere",
    main: [
      "class Page { toJSON(): unknown { return 0; } id = 1; }",
      "function report(value: unknown, note: unknown): void { JSON.stringify(value); void note; }",
      'report(new Page(), "draft");',
    ],
    methods: { "Page.toJSON": "used" },
  },
  {
    title: "a function a namespace merges with hands on",
    main: [
      "class Flyer { toJSON(): unknown { return 0; } id = 1; }",
      "function announce(value: unknown): void { JSON.stringify(value); }",
      "namespace announce { export const tone = 1; }",
      "announce(new Flyer());",
    ],
    methods: { "Flyer.toJSON": "used" },
  },
  {
    title: "a value passed to a callback the project's own function receives",
    main: [
      "class Leaf { toJSON(): unknown { return 0; } id = 1; }",
      "function each(visit: (value: unknown) => void): void { visit(new Leaf()); }",
      "each(() => undefined);",
    ],
    methods: { "Leaf.toJSON": "possible" },
  },
  {
    title: "a value passed to a member a mapped type of the project declares",
    main: [
      'type Api = { [K in "send"]: (value: unknown) => void };',
      "const api: Api = { send: () => undefined };",
      "class Leaf { toJSON(): unknown { return 0; } id = 1; }",
      "api.send(new Leaf());",
    ],
    methods: { "Leaf.toJSON": "possible" },
  },
  {
    title: "a value passed to a typed parameter outside the analysis, called or through call",
    main: [
      'import { place } from "@example/sink";',
      "class Plate { toJSON(): unknown { return 0; } id = 1; }",
      "class Dish { toJSON(): unknown { return 0; } id = 1; }",
      "place(new Plate());",
      "place.call(undefined, new Dish());",
    ],
    methods: { "Plate.toJSON": "possible", "Dish.toJSON": "possible" },
  },
  {
    title:
      "reads a direct call by the overload it resolves to, and a call through call by any overload",
    main: [
      'import { store } from "@example/sink";',
      "class Shelf { toJSON(): unknown { return 0; } id = 1; }",
      "class Bin { toJSON(): unknown { return 0; } id = 1; }",
      "store(new Shelf());",
      "store.call(undefined, new Bin(), 1);",
    ],
    methods: { "Shelf.toJSON": "possible", "Bin.toJSON": "used" },
  },
  {
    title: "passes on through call every argument after the value bound to `this`",
    main: [
      "class Alpha { toJSON(): unknown { return 0; } id = 1; }",
      "class Beta { toJSON(): unknown { return 0; } id = 1; }",
      "console.log.call(console, new Alpha(), new Beta());",
    ],
    methods: { "Alpha.toJSON": "used", "Beta.toJSON": "used" },
  },
  {
    title: "reads an apply argument that is no array literal as the arguments it holds",
    main: [
      "class Gamma { toJSON(): unknown { return 0; } id = 1; }",
      "const list: [Gamma] = [new Gamma()];",
      "JSON.stringify.apply(JSON, list);",
    ],
    methods: { "Gamma.toJSON": "used" },
  },
  {
    title: "reads a bound function outside the analysis against its own parameters",
    main: [
      'import { hold } from "@example/sink";',
      "class Head { toJSON(): unknown { return 0; } id = 1; }",
      "class Tail { toJSON(): unknown { return 0; } id = 1; }",
      "hold.bind(undefined, new Head())(new Tail());",
    ],
    methods: { "Head.toJSON": "used", "Tail.toJSON": "possible" },
  },
  {
    title:
      "reads a call of what a call through call answers as a call of that answer, not of the function",
    main: [
      "class Lead { toJSON(): unknown { return 0; } id = 1; }",
      "class Lag { toJSON(): unknown { return 0; } id = 1; }",
      "function pair(first: unknown, second?: unknown): () => void {",
      "  JSON.stringify(first);",
      "  JSON.stringify(second);",
      "  return () => undefined;",
      "}",
      "pair.call(undefined, new Lead())(new Lag());",
    ],
    methods: { "Lead.toJSON": "used", "Lag.toJSON": "possible" },
  },
  {
    title:
      "has its type's data members read where a type parameter nothing constrains types the parameter, and not where a constraint names the type or the result hands the value back",
    main: [
      'import { echo, keyed, send } from "./lib.js";',
      "type Payload = { toJSON?(): unknown; title: string; body: string };",
      "type Keyed = { id: string; note: string };",
      'const payload: Payload = { title: "t", body: "b" };',
      'const record: Keyed = { id: "i", note: "n" };',
      'await send("u", payload);',
      "keyed(record);",
      "type Echoed = { kept: string; dropped: string };",
      'const echoed: Echoed = { kept: "k", dropped: "d" };',
      "console.log((await echo(echoed)).kept);",
    ],
    others: {
      "lib.d.ts":
        "export declare function send<D>(url: string, data?: D): Promise<void>;\nexport declare function keyed<D extends { id: string }>(data: D): void;\nexport declare function echo<D>(data: D): Promise<Awaited<D>>;\n",
    },
    methods: { "Payload.toJSON": "used" },
  },
  {
    title: "each value passed to it, through a parameter that hands it on",
    main: [
      "interface Args { toJSON?(): unknown; port?: number; seed?: string }",
      "function command(args: { [key: string]: unknown }): string[] {",
      "  return Object.keys(args).map((key) => `--${key}=${String(args[key])}`);",
      "}",
      "function start(args: any): string[] { return command(args); }",
      "const args: Args = {};",
      "args.port = 1;",
      'args.seed = "s";',
      "console.log(start(args));",
    ],
    methods: { "Args.toJSON": "used" },
  },
  {
    title:
      "each value passed to a parameter typed by named properties and a string index signature",
    main: [
      "interface Args { toJSON?(): unknown; port?: number; seed?: string }",
      "function command(args: { [key: string]: unknown }): string[] {",
      "  return Object.keys(args).map((key) => `--${key}=${String(args[key])}`);",
      "}",
      "function start(args: { port?: number; [key: string]: unknown }): string[] {",
      "  return command(args);",
      "}",
      "const args: Args = {};",
      "args.port = 1;",
      'args.seed = "s";',
      "console.log(start(args));",
    ],
    methods: { "Args.toJSON": "used" },
  },
  {
    title:
      "a callback the function passes on enumerates, and none a nested function nothing calls enumerates",
    main: [
      "interface Args { toJSON?(): unknown; port?: number; seed?: string }",
      "interface Other { toJSON?(): unknown; kept?: number; spare?: string }",
      "function command(args: { [key: string]: unknown }): string[] {",
      "  return [1].flatMap(() => Object.keys(args));",
      "}",
      "function never(other: { [key: string]: unknown }): number {",
      "  function unused(): string[] { return Object.keys(other); }",
      "  return 1;",
      "}",
      'const args: Args = { port: 1, seed: "s" };',
      "const other: Other = {};",
      "console.log(command(args), never(other));",
    ],
    methods: { "Args.toJSON": "used", "Other.toJSON": "used" },
  },
  {
    title: "holds back nothing where an `Object` of the project's own takes the parameter",
    main: [
      "interface Args { toJSON?(): unknown; port?: number; seed?: string }",
      "const Object = { keys: (_: unknown): string[] => [] };",
      "function command(args: { [key: string]: unknown }): string[] {",
      "  return Object.keys(args);",
      "}",
      "const args: Args = {};",
      "console.log(command(args));",
    ],
    methods: { "Args.toJSON": "dead" },
  },
  {
    title: "holds back nothing where the function reads its parameter by no enumeration",
    main: [
      "interface Args { toJSON?(): unknown; port?: number; seed?: string }",
      "function command(args: { [key: string]: unknown }): unknown {",
      '  return args["port"];',
      "}",
      "const args: Args = {};",
      "args.port = 1;",
      "console.log(command(args));",
    ],
    methods: { "Args.toJSON": "dead" },
  },
  {
    title: "each call passes for the parameter, through the generic functions that hand it on",
    main: [
      "interface Payload { toJSON?(): unknown; kept: string; disabled?: boolean }",
      "interface Other { toJSON?(): unknown; spare?: string }",
      "interface Options<T> { method: string; body?: T | string }",
      "class Client { toJSON(): unknown { return 0; }",
      "  post<ReqT>(path: string, json?: ReqT): string {",
      "    const options: Options<ReqT> = Object.assign({ method: path }, { body: json });",
      "    return this.request<ReqT>(options);",
      "  }",
      "  request<ReqT>(options: Options<ReqT>): string {",
      "    return this.send(options);",
      "  }",
      "  private send<ReqT>(options: Options<ReqT>): string {",
      '    return typeof options.body === "string" ? options.body : JSON.stringify(options.body);',
      "  }",
      "}",
      "function unrelated<T>(value: T): T { return value; }",
      'const payload: Payload = { kept: "k" };',
      "payload.disabled = true;",
      "const other: Other = {};",
      "unrelated(other);",
      'console.log(new Client().post("/p", payload));',
    ],
    methods: { "Payload.toJSON": "used", "Other.toJSON": "dead", "Client.toJSON": "dead" },
  },
  {
    title: "a call through call passes for the parameter",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "const copied = box;",
      "function outer<T>(value: T): string { return box.call(undefined, value); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call through apply passes for the parameter",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "const copied = box;",
      "function outer<T>(value: T): string { return box.apply(undefined, [value]); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call through a called bind passes for the parameter",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "const copied = box;",
      "function outer<T>(value: T): string { return box.bind(undefined)(value); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call through bind with the argument bound passes for the parameter",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "const copied = box;",
      "function outer<T>(value: T): string { return box.bind(undefined, value)(); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call through a variable that copies it passes for the parameter",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "const copied = box;",
      "function outer<T>(value: T): string { return copied(value); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call through call on a variable that copies it passes for the parameter",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "const copied = box;",
      "function outer<T>(value: T): string { return copied.call(undefined, value); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call passes through an import that renames the function",
    main: [
      'import { box as packed } from "./box.ts";',
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function outer<T>(value: T): string { return packed(value); }",
      "console.log(outer(new Parcel()));",
    ],
    others: {
      "box.ts": "export function box<T>(value: T): string { return JSON.stringify(value); }\n",
    },
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a type a same-named function of another scope is called with",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "class Other { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "function outer<T>(value: T): string { return box(value); }",
      "function elsewhere(): void { const box = (value: Other): Other => value; box(new Other()); }",
      "elsewhere();",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used", "Other.toJSON": "dead" },
  },
  {
    title: "an indirect call binds where it spreads a tuple",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "function outer<T>(...value: [T]): string { return box.call(undefined, ...value); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "an indirect call binds where it spreads an array",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "function outer<T>(...value: T[]): string { return box.call(undefined, ...value); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "an indirect call binds where it applies a list that is no literal",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "function outer<T>(value: T): string { const list = [value]; return box.apply(undefined, list); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "an indirect call binds where it applies a tuple that is no literal",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(value: T): string { return JSON.stringify(value); }",
      "function outer<T>(value: T): string { const list: [T] = [value]; return box.apply(undefined, list); }",
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a value an outside generic takes unconstrained, called directly",
    main: [
      'import { hold } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "hold(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function hold<T>(value: T): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value an outside generic takes unconstrained, called through call",
    main: [
      'import { hold } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "hold.call(undefined, new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function hold<T>(value: T): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside generic, after a tuple spread fills its first place",
    main: [
      'import { hold } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const pair: [string, Parcel] = ["x", new Parcel()];',
      'const two: [string, string] = ["a", "b"];',
      "const parcels: Parcel[] = [];",
      "hold.call(undefined, ...pair);",
    ],
    others: {
      "outside.ts": "export declare function hold<T>(label: string, value: T): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside unknown parameter, after a tuple spread, called directly",
    main: [
      'import { hold } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const pair: [string, Parcel] = ["x", new Parcel()];',
      'const two: [string, string] = ["a", "b"];',
      "const parcels: Parcel[] = [];",
      "hold(...two, new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function hold(a: string, b: string, c: unknown): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside unknown parameter, after a tuple spread, through call",
    main: [
      'import { hold } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const pair: [string, Parcel] = ["x", new Parcel()];',
      'const two: [string, string] = ["a", "b"];',
      "const parcels: Parcel[] = [];",
      "hold.call(undefined, ...two, new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function hold(a: string, b: string, c: unknown): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside generic, through apply of an array",
    main: [
      'import { hold } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const pair: [string, Parcel] = ["x", new Parcel()];',
      'const two: [string, string] = ["a", "b"];',
      "const parcels: Parcel[] = [];",
      'hold.apply(undefined, ["a", ...parcels]);',
    ],
    others: {
      "outside.ts": "export declare function hold<T>(label: string, ...values: T[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a later element of a rest tuple binds, called directly",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function emit<T>(...value: [string, T]): string { return JSON.stringify(value[1]); }",
      'emit("x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "a later element of a rest tuple binds, through call",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function emit<T>(...value: [string, T]): string { return JSON.stringify(value[1]); }",
      'emit.call(undefined, "x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "a forwarding call binds where it spreads a rest tuple into later places",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(label: string, value: T): string { return JSON.stringify(value); }",
      "function rest<T>(first: string, ...values: T[]): string { return JSON.stringify(values); }",
      "function outer<T>(...value: [string, T]): string { return box.call(undefined, ...value); }",
      'console.log(outer("x", new Parcel()));',
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "a forwarding call binds where it passes it past the callee's parameter count, before an array spread",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function box<T>(label: string, value: T): string { return JSON.stringify(value); }",
      "function rest<T>(first: string, ...values: T[]): string { return JSON.stringify(values); }",
      'function outer<T>(value: T): string { const extras: string[] = []; return rest.call(undefined, "a", "b", value, ...extras); }',
      "console.log(outer(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "passed to a rest tuple's unknown element of a function that hands it on",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function send(...value: [string, unknown]): void { JSON.stringify(value); }",
      'send("x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "passed to an unknown element of a union rest of a function that hands it on",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function send(...value: [string, unknown] | [string]): void { JSON.stringify(value); }",
      'send("x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "passed to a union rest's array of unknown of a function that hands it on",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function send(...value: [string] | unknown[]): void { JSON.stringify(value); }",
      'send("x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "passed to an unknown element of a branded rest of a function that hands it on",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function send(...value: [string, unknown] & { readonly __args?: never }): void { JSON.stringify(value); }",
      'send("x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title:
      "passed to an unknown element of a rest intersected with an array of a function that hands it on",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function send(...value: [string, unknown] & unknown[]): void { JSON.stringify(value); }",
      'send("x", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "a value passed to an outside rest typed by a type parameter, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit<A extends unknown[]>(...args: A): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a type parameter, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit<A extends unknown[]>(...args: A): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a type parameter, through apply",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.apply(undefined, ["a", new Parcel()]);',
    ],
    others: {
      "outside.ts": "export declare function emit<A extends unknown[]>(...args: A): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a type parameter of a tuple, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts":
        "export declare function emit<A extends [string, unknown]>(...args: A): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a type parameter of a tuple, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts":
        "export declare function emit<A extends [string, unknown]>(...args: A): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a union of tuples, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] | [number]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a union of tuples, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] | [number]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a union of a tuple and an array, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] | number[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a union of a tuple and an array, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] | number[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a union of a tuple and an array, through apply",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.apply(undefined, ["a", new Parcel()]);',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] | number[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a union of tuples none of which covers the place",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string] | [number]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a branded tuple, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts":
        "export declare function emit(...args: [name: string, value: unknown] & { readonly __args?: never }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a branded tuple, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts":
        "export declare function emit(...args: [name: string, value: unknown] & { readonly __args?: never }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside rest typed by a branded tuple, through apply",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.apply(undefined, ["a", new Parcel()]);',
    ],
    others: {
      "outside.ts":
        "export declare function emit(...args: [name: string, value: unknown] & { readonly __args?: never }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a tuple and an array intersected, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] & unknown[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a tuple and an array intersected, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] & unknown[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a tuple and an array intersected, through apply",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.apply(undefined, ["a", new Parcel()]);',
    ],
    others: {
      "outside.ts": "export declare function emit(...args: [string, unknown] & unknown[]): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a mapped type over a type parameter, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit("a", new Parcel());',
    ],
    others: {
      "outside.ts":
        "export declare function emit<T extends unknown[]>(...args: { [K in keyof T]: T[K] | undefined }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside rest typed by a mapped type over a type parameter, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'emit.call(undefined, "a", new Parcel());',
    ],
    others: {
      "outside.ts":
        "export declare function emit<T extends unknown[]>(...args: { [K in keyof T]: T[K] | undefined }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value an open list passes to an outside rest typed by an interface over an array, through apply",
    main: [
      'import { emit, type Args } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const list: Args = ["a", new Parcel()];',
      "emit.apply(undefined, list);",
    ],
    others: {
      "outside.ts":
        "export interface Args extends Array<unknown> { toJSON?(): unknown; 0: string }\nexport declare function emit(...args: Args): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used", "Args.toJSON": "used" },
  },
  {
    title:
      "a value an open list passes to an outside rest typed by an interface over an array, through a spread",
    main: [
      'import { emit, type Args } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const list: Args = ["a", new Parcel()];',
      "emit(...list);",
    ],
    others: {
      "outside.ts":
        "export interface Args extends Array<unknown> { toJSON?(): unknown; 0: string }\nexport declare function emit(...args: Args): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used", "Args.toJSON": "used" },
  },
  {
    title:
      "a value an open list passes to an outside rest typed by an interface over an array, through call with a spread",
    main: [
      'import { emit, type Args } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const list: Args = ["a", new Parcel()];',
      "emit.call(undefined, ...list);",
    ],
    others: {
      "outside.ts":
        "export interface Args extends Array<unknown> { toJSON?(): unknown; 0: string }\nexport declare function emit(...args: Args): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used", "Args.toJSON": "used" },
  },
  {
    title:
      "a value an open list passes to an outside rest typed by an interface over a readonly array, through a spread",
    main: [
      'import { emit, type Args } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const list: Args = ["a", new Parcel()];',
      "emit(...list);",
    ],
    others: {
      "outside.ts":
        "export interface Args extends ReadonlyArray<unknown> { toJSON?(): unknown; readonly 0: string }\nexport declare function emit(...args: Args): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used", "Args.toJSON": "used" },
  },
  {
    title:
      "a value an open list passes to an outside rest typed by a readonly array, through a spread",
    main: [
      'import { emit, type Args } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      'const list: Args = ["a", new Parcel()];',
      "emit(...list);",
    ],
    others: {
      "outside.ts":
        "export type Args = readonly unknown[];\nexport declare function emit(...args: Args): void;\n",
    },
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Readonly of a type parameter, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: Readonly<T>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Partial of a type parameter, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: Partial<T>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by a written mapped type over a type parameter, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: { [K in keyof T]: T[K] }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Readonly of a type parameter, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit.call(undefined, new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: Readonly<T>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Readonly of a type parameter, through apply",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit.apply(undefined, [new Parcel()]);",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: Readonly<T>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by a mapped type over a type parameter its keys are constrained to, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T, K extends keyof T>(x: Pick<T, K>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Omit of a type parameter, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T, K extends keyof T>(x: Omit<T, K>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside parameter typed by Omit of a type parameter, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit.call(undefined, new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T, K extends keyof T>(x: Omit<T, K>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Omit of a type parameter and a literal key, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit.call(undefined, new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: Omit<T, never>): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by a written mapped type over the keys of a type parameter but one, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts":
        'export declare function emit<T>(x: { [P in Exclude<keyof T, "x">]: T[P] }): void;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by a mapped type over a type parameter that remaps its keys, through bind",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit.bind(undefined, new Parcel())();",
    ],
    others: {
      "outside.ts":
        "export declare function emit<T>(x: { [K in keyof T as `get${string & K}`]: () => T[K] }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Readonly of a type parameter, whatever the result names (<T>(x: Readonly<T>): T)",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T>(x: Readonly<T>): T;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Omit of a type parameter, whatever the result names (<T, K extends keyof T>(x: Omit<T, K>): T)",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T, K extends keyof T>(x: Omit<T, K>): T;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by a written mapped type over a type parameter, whatever the result names (<T>(x: { [K in keyof T]: T[K] }): { [K in keyof T]: T[K] })",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T>(x: { [K in keyof T]: T[K] }): { [K in keyof T]: T[K] };\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside parameter typed by Readonly of a type parameter, whatever the result names (<T>(x: Readonly<T>): { [K in keyof T]: T[K] })",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T>(x: Readonly<T>): { [K in keyof T]: T[K] };\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "holds back the private members of a class whose mapped copy a result hands to JSON.stringify",
    main: [
      'import { emit } from "./outside.ts";',
      "class Parcel { toJSON(): unknown { return 0; } private secret = 1; id = 2; }",
      "export const out = JSON.stringify(emit(new Parcel()));",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: Readonly<T>): T;\n",
    },
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a class passed to an outside parameter typed by a type parameter the result names",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T>(x: T): T;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a class passed to an outside parameter typed by Readonly of a type parameter a constraint names the type of",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T extends Parcel>(x: Readonly<T>): void;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a class an open spread passes to an outside rest typed by a type parameter the result names, called directly",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "const parcels: Parcel[] = [new Parcel()];",
      "emit(...parcels).length;",
    ],
    others: {
      "outside.ts": "export declare function emit<A extends unknown[]>(...args: A): A;\n",
    },
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title:
      "a class an open spread passes to an outside rest typed by a type parameter the result names, through call",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "const parcels: Parcel[] = [new Parcel()];",
      "emit.call(undefined, ...parcels).length;",
    ],
    others: {
      "outside.ts": "export declare function emit<A extends unknown[]>(...args: A): A;\n",
    },
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title:
      "a class an open spread passes to an outside rest typed by a type parameter the result names, through apply",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "const parcels: Parcel[] = [new Parcel()];",
      "emit.apply(undefined, parcels).length;",
    ],
    others: {
      "outside.ts": "export declare function emit<A extends unknown[]>(...args: A): A;\n",
    },
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title: "a call binds to a parameter typed by a type parameter that its function serializes",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<T>(value: T): string { return JSON.stringify(value); }",
      "console.log(emit(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "a call binds to a parameter typed by Readonly of a type parameter that its function serializes",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<T>(value: Readonly<T>): string { return JSON.stringify(value); }",
      "console.log(emit(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "a call binds to a parameter typed by Omit of a type parameter that its function serializes",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<T>(value: Omit<T, never>): string { return JSON.stringify(value); }",
      "console.log(emit(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "a call binds to a parameter typed by a written mapped type over the keys of a type parameter but one that its function serializes",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      'function emit<T>(value: { [P in Exclude<keyof T, "x">]: T[P] }): string { return JSON.stringify(value); }',
      "console.log(emit(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "an open spread binds to a rest typed by a type parameter it serializes, called directly",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<A extends unknown[]>(...args: A): string { return JSON.stringify(args); }",
      "const parcels: Parcel[] = [new Parcel()];",
      "console.log(emit(...parcels));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "an open spread binds to a rest typed by a type parameter it serializes, through call",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<A extends unknown[]>(...args: A): string { return JSON.stringify(args); }",
      "const parcels: Parcel[] = [new Parcel()];",
      "console.log(emit.call(undefined, ...parcels));",
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a class at a place an outside union rest types with it, called directly",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(...args: [Parcel, unknown] | [Parcel]): void;",
      "emit(new Parcel(), 1);",
    ],
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title: "a class at a place an outside union rest types with it, through call",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(...args: [Parcel, unknown] | [Parcel]): void;",
      "emit.call(undefined, new Parcel(), 1);",
    ],
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title: "a class at a place an outside union rest types with it, through apply",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(...args: [Parcel, unknown] | [Parcel]): void;",
      "emit.apply(undefined, [new Parcel(), 1]);",
    ],
    methods: { "Parcel.toJSON": "possible", "Parcel.toString": "possible" },
  },
  {
    title:
      "a class an outside overload types beside a shorter one with a union of tuples, through call",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(...args: [string] | [number]): void;",
      "declare function emit(a: string, b: Parcel): void;",
      'emit.call(undefined, "a", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a class an outside overload types beside a shorter one with a union of tuples, through apply",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(...args: [string] | [number]): void;",
      "declare function emit(a: string, b: Parcel): void;",
      'emit.apply(undefined, ["a", new Parcel()]);',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a class an outside overload types beside a shorter one with a tuple, through call",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(...args: [string]): void;",
      "declare function emit(a: string, b: Parcel): void;",
      'emit.call(undefined, "a", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a class an outside overload types beside a shorter one with a fixed parameter, through call",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function emit(a: string): void;",
      "declare function emit(a: string, b: Parcel): void;",
      'emit.call(undefined, "a", new Parcel());',
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a call binds to a rest typed by a type parameter it serializes, called directly",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<A extends unknown[]>(...args: A): string { return JSON.stringify(args); }",
      'console.log(emit("a", new Parcel()));',
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a call binds to a rest typed by a type parameter it serializes, through call",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function emit<A extends unknown[]>(...args: A): string { return JSON.stringify(args); }",
      'console.log(emit.call(undefined, "a", new Parcel()));',
    ],
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title:
      "a class a fixed tuple spread puts at a place of a function that serializes the other place",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function hold(p: Parcel, v: unknown): string { return String(p instanceof Parcel) + JSON.stringify(v); }",
      'const pair: [Parcel, string] = [new Parcel(), "s"];',
      "console.log(hold(...pair));",
    ],
    methods: { "Parcel.toJSON": "dead" },
  },
  {
    title:
      "a class a fixed tuple spread puts at a place of a function that serializes the other place, through call",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "function hold(p: Parcel, v: unknown): string { return String(p instanceof Parcel) + JSON.stringify(v); }",
      'const pair: [Parcel, string] = [new Parcel(), "s"];',
      "console.log(hold.call(undefined, ...pair));",
    ],
    methods: { "Parcel.toJSON": "dead" },
  },
  {
    title:
      "a class a fixed tuple spread puts at a place of an outside function whose other place is unknown",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "declare function hold(p: Parcel, v: unknown): void;",
      'const pair: [Parcel, string] = [new Parcel(), "s"];',
      "hold(...pair);",
    ],
    methods: { "Parcel.toJSON": "possible" },
  },
  {
    title:
      "a class a fixed tuple spread puts at a place of an outside generic whose other place is unconstrained",
    main: [
      "class Parcel { toJSON(): unknown { return 0; } id = 1; }",
      "declare function hold<T>(p: Parcel, v: T): void;",
      'const pair: [Parcel, string] = [new Parcel(), "s"];',
      "hold(...pair);",
    ],
    methods: { "Parcel.toJSON": "possible" },
  },
  {
    title: "a fixed tuple spread puts at the serialized place of a function of the project",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "function send(v: unknown, label: string): string { return label + JSON.stringify(v); }",
      'const pair: [Parcel, string] = [new Parcel(), "s"];',
      "console.log(send(...pair));",
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "dead" },
  },
  {
    title: "a fixed tuple spread puts at the serialized place of an outside function",
    main: [
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "declare function send(v: unknown, label: string): void;",
      'const pair: [Parcel, string] = [new Parcel(), "s"];',
      "send(...pair);",
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "each destination of one type parameter holds back, logged, then serialized",
    main: [
      'class Parcel { id = 1; toJSON(): number { return this.id; } toString(): string { return ""; } }',
      "function emit<T>(value: T): string { console.log(value); return JSON.stringify(value); }",
      "console.log(emit(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "each destination of one type parameter holds back, serialized, then logged",
    main: [
      'class Parcel { id = 1; toJSON(): number { return this.id; } toString(): string { return ""; } }',
      "function emit<T>(value: T): string { const text = JSON.stringify(value); console.log(value); return text; }",
      "console.log(emit(new Parcel()));",
    ],
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "its value holds",
    main: [
      'import type { Chain } from "chain";',
      "class Parcel { toJSON(): unknown { return 0; } private secret = 1; id = 2; }",
      "const chain: Chain<Parcel> = { value: new Parcel() };",
      "export const out = JSON.stringify(chain);",
    ],
    others: {
      "node_modules/chain/package.json": '{"name":"chain","version":"1.0.0","types":"index.d.ts"}',
      "node_modules/chain/index.d.ts":
        "export interface Chain<T> { value: T; next?: Chain<[T]> }\n",
    },
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "its value holds, its value declared first",
    main: [
      'import type { Chain } from "chain";',
      "class Parcel { toJSON(): unknown { return 0; } private secret = 1; id = 2; }",
      "declare function make(): Chain<Parcel>;",
      "export const out = JSON.stringify(make());",
    ],
    others: {
      "node_modules/chain/package.json": '{"name":"chain","version":"1.0.0","types":"index.d.ts"}',
      "node_modules/chain/index.d.ts":
        "export interface Chain<T> { value: T; next?: Chain<[T]> }\n",
    },
    methods: { "Parcel.toJSON": "used" },
  },
  {
    title: "a value passed to an object type over the type parameter",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit({ value: new Parcel() });",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: { value: T }): void;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to a mapped type whose template is an object type over the type parameter",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit({ box: { value: new Parcel() } });",
    ],
    others: {
      "outside.ts": 'export declare function emit<T>(x: { [K in "box"]: { value: T } }): void;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value passed to an outside method whose result is this",
    main: [
      'import { Log } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "const log = new Log<Parcel>();",
      "log.add(new Parcel());",
    ],
    others: {
      "outside.ts":
        "export declare class Log<T> { toJSON(): unknown { return 0; } add(x: T): this; }\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used", "Log.toJSON": "dead" },
  },
  {
    title:
      "a value passed to an outside function whose result holds it in an object type the result is",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(x: T): { value: T };\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside function whose result holds it in a promise of an object type",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(body: T): Promise<{ data: T }>;\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title:
      "a value passed to an outside function whose result holds it in an object type beside another member",
    main: [
      'import { emit } from "./outside.ts";',
      'class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "emit(new Parcel());",
    ],
    others: {
      "outside.ts": "export declare function emit<T>(body: T): { sent: T; ok: boolean };\n",
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "a value handed back through a function the result returns",
    main: [
      'import { emit } from "./outside.ts";',
      'import { Parcel } from "./parcel.ts";',
      "console.log(emit(new Parcel()));",
    ],
    others: {
      "parcel.ts":
        'export class Parcel { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }\n',
      "outside.ts":
        'import type { Parcel } from "./parcel.ts";\nexport declare function emit<T>(x: T): () => T;\n',
    },
    methods: { "Parcel.toJSON": "used", "Parcel.toString": "used" },
  },
  {
    title: "takes nothing from what the type parameter's constraint holds at other calls",
    main: [
      'import { hold } from "./outside.ts";',
      "const strings: string[] = [];",
      "function listed<A extends unknown[]>(...items: A): A { return items; }",
      "function save<T>(...v: [T] & unknown[]): string { return JSON.stringify(v); }",
      'class Sent { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "hold.apply(undefined, listed(new Sent(), ...strings));",
      'class Saved { toJSON(): unknown { return 0; } id = 1; toString(): string { return ""; } }',
      "save.apply(undefined, [new Saved()]);",
    ],
    others: {
      "outside.ts": "export declare function hold<T>(...v: T[]): void;\n",
    },
    methods: {
      "Sent.toJSON": "used",
      "Sent.toString": "used",
      "Saved.toJSON": "used",
      "Saved.toString": "possible",
    },
  },
  {
    title: "asserted object through promise then json",
    main: [
      "export const out: string[] = [];",
      "",
      "class Asserted { toJSON(): unknown { return 0; }",
      "  first = 1;",
      "  second = 2;",
      "}",
      "",
      "void Promise.resolve(new Asserted() as object).then((value) => {",
      "  out.push(JSON.stringify(value));",
      "});",
    ],
    methods: { "Asserted.toJSON": "used" },
  },
  {
    title: "empty view through identity json",
    main: [
      "export const out: string[] = [];",
      "",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "",
      "class Viewed { toJSON(): unknown { return 0; }",
      "  first = 1;",
      "  second = 2;",
      "}",
      "",
      "const view: {} = new Viewed();",
      "out.push(JSON.stringify(identity(view)));",
    ],
    methods: { "Viewed.toJSON": "possible" },
  },
  {
    title: "asserted identity beside direct use",
    main: [
      "export const out: string[] = [];",
      "",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "",
      "class Asserted { toJSON(): unknown { return 0; }",
      "  first = 1;",
      "  second = 2;",
      "}",
      "",
      "out.push(JSON.stringify(identity(new Asserted() as object)));",
      "",
      "class Direct { toJSON(): unknown { return 0; }",
      "  first = 1;",
      "  second = 2;",
      "}",
      "",
      "out.push(JSON.stringify(new Direct()));",
    ],
    methods: { "Asserted.toJSON": "possible", "Direct.toJSON": "used" },
  },
  {
    title: "an object goes to a serializer through any operand",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function identity<T>(x: T): T { return x; }",
      "out.push(JSON.stringify(identity(new P() as any)));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through array map",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "const xs = [new P() as object].map((v) => v);",
      "out.push(JSON.stringify(xs[0]));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through constrained",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function pass<T extends object>(x: T): T { return x; }",
      "out.push(JSON.stringify(pass(new P() as object)));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through explicit object",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function identity<T>(x: T): T { return x; }",
      "out.push(JSON.stringify(identity<object>(new P())));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through explicit unknown",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function identity<T>(x: T): T { return x; }",
      "out.push(JSON.stringify(identity<unknown>(new P())));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through generic method",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "class Box { toJSON(): unknown { return 0; } id<T>(x: T): T { return x; } }",
      "out.push(JSON.stringify(new Box().id(new P() as object)));",
    ],
    methods: { "P.toJSON": "possible", "Box.toJSON": "dead" },
  },
  {
    title: "an object goes to a serializer through nested identity",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function identity<T>(x: T): T { return x; }",
      "out.push(JSON.stringify(identity(identity(new P() as object))));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through overloads",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function id(x: object): object;",
      "function id<T>(x: T): T;",
      "function id(x: unknown): unknown { return x; }",
      "out.push(JSON.stringify(id(new P() as object)));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through promise chain",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "void Promise.resolve(new P() as object).then((v) => v).then((v) => { out.push(JSON.stringify(v)); });",
    ],
    methods: { "P.toJSON": "used" },
  },
  {
    title: "an object goes to a serializer through return inference",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "const held: object = new P();",
      "function run<T>(f: () => T): T { return f(); }",
      "out.push(JSON.stringify(run(() => held)));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through var of call",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function identity<T>(x: T): T { return x; }",
      "const r = identity(new P() as object);",
      "out.push(JSON.stringify(r));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "an object goes to a serializer through wrapper obj",
    main: [
      "export const out: string[] = [];",
      "class P { toJSON(): unknown { return 0; } pa = 1; pb = 2; }",
      "function wrap<T>(x: T): { v: T } { return { v: x }; }",
      "out.push(JSON.stringify(wrap(new P() as object).v));",
    ],
    methods: { "P.toJSON": "possible" },
  },
  {
    title: "new-promise hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "void new Promise<object>((r) => r(new P())).then((v) => { out.push(JSON.stringify(v)); });",
    ],
    methods: { "P.toJSON": "possible", "Q.toJSON": "dead" },
  },
  {
    title: "lib-array-map hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "out.push(JSON.stringify([new P() as object].map((v) => v)[0]));",
    ],
    methods: { "P.toJSON": "possible", "Q.toJSON": "dead" },
  },
  {
    title: "lib-array-of hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "out.push(JSON.stringify(Array.of(new P() as object)[0]));",
    ],
    methods: { "P.toJSON": "used", "Q.toJSON": "dead" },
  },
  {
    title: "thunk-generic hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "function g<T>(f: () => T): T { return f(); }",
      "out.push(JSON.stringify(g(() => new P() as object)));",
    ],
    methods: { "P.toJSON": "possible", "Q.toJSON": "dead" },
  },
  {
    title: "generic-class-ctor hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "class Holder<T> { toJSON(): unknown { return 0; } constructor(public v: T) {} get(): T { return this.v; } }",
      "out.push(JSON.stringify(new Holder(new P() as object).get()));",
    ],
    methods: { "P.toJSON": "possible", "Q.toJSON": "dead", "Holder.toJSON": "dead" },
  },
  {
    title: "as-unknown-as-Q-identity hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "out.push(JSON.stringify(identity(new P() as unknown as Q)));",
    ],
    methods: { "P.toJSON": "used", "Q.toJSON": "used" },
  },
  {
    title: "toJSON-chain hands a serializer a value typed `object`",
    main: [
      "class P { toJSON(): unknown { return 0; }",
      "  a = 1;",
      "  b = 2;",
      "}",
      "class Q { toJSON(): unknown { return 0; }",
      "  q = 3;",
      "}",
      "export const out: string[] = [];",
      "function identity<T>(value: T): T {",
      "  return value;",
      "}",
      "const t = { toJSON(): object { return new P(); } };",
      "out.push(JSON.stringify(identity(t as object)));",
    ],
    methods: { "P.toJSON": "possible", "Q.toJSON": "dead" },
  },
  {
    title: "a generic serializer read as a value may be handed",
    main: [
      "export const out: string[] = [];",
      "",
      "function save<T>(value: T): string {",
      "  return JSON.stringify(value);",
      "}",
      "",
      "class Sent { toJSON(): unknown { return 0; }",
      "  first = 1;",
      "  second = 2;",
      "}",
      "",
      "const saver = { save };",
      "out.push(saver.save(new Sent() as object));",
    ],
    methods: { "Sent.toJSON": "used" },
  },
  {
    title: "what a function called where it is written answers goes only where the call does",
    main: [
      "class Tested { toJSON(): unknown { return 0; } }",
      "class Kept { toJSON(): unknown { return 0; } }",
      'function isText(x: unknown): boolean { return typeof x === "string"; }',
      "const held: unknown[] = [];",
      "console.log(isText((() => new Tested())()));",
      "held.push((function () { return new Kept(); })());",
      "console.log(held.length);",
    ],
    methods: { "Tested.toJSON": "dead", "Kept.toJSON": "possible" },
  },
  {
    title: "the class itself, by its own static methods",
    main: [
      'class Payload { static toJSON(): number { return 42; } static toString(): string { return ""; } }',
      'class One { toString(): string { return "one"; } }',
      "console.log(JSON.stringify(Payload), `${One}`, new One() instanceof One);",
    ],
    methods: { "Payload.toJSON": "used", "Payload.toString": "dead", "One.toString": "dead" },
  },
  {
    title: "a loop that assigns each value to a target declared before it",
    main: [
      "interface View { id: number }",
      "class Item { id = 1; toJSON(): number { return this.id; } }",
      "class Other { id = 1; toJSON(): number { return this.id; } }",
      "class Third { id = 1; toJSON(): number { return this.id; } }",
      "let view: View;",
      "let key: string;",
      "for (view of [new Item()]) { console.log(JSON.stringify(view)); }",
      'for ([key, view] of new Map([["k", new Other()]])) { console.log(key); }',
      "for (const one of [new Third()]) { console.log(one.id); }",
    ],
    methods: { "Item.toJSON": "used", "Other.toJSON": "used", "Third.toJSON": "dead" },
  },
  {
    title: "what a copy puts under another type",
    main: [
      "interface View { id: number }",
      "class Item { id = 1; toJSON(): number { return this.id; } }",
      "class Loose { id = 1; toJSON(): number { return this.id; } }",
      "const state: { view?: View; any?: unknown } = {};",
      "Object.assign(state, { view: new Item(), any: new Loose() });",
      "console.log(JSON.stringify(state));",
    ],
    methods: { "Item.toJSON": "used", "Loose.toJSON": "used" },
  },
  {
    title: "a loose comparison with a number, and none with nothing or with another object",
    main: [
      "class Counter { valueOf(): number { return 1; } }",
      "class Typed { valueOf(): number { return 1; } }",
      "class Absent { valueOf(): number { return 1; } }",
      "class Same { valueOf(): number { return 1; } }",
      "class Tested { valueOf(): number { return 1; } }",
      "function isOne(value: any): boolean { return value == 1; }",
      "function isNone(value: any): boolean { return value == null; }",
      "const typed: Typed | number = Math.random() > 2 ? 3 : new Typed();",
      "const absent: Absent | undefined = [new Absent()][0];",
      "const same = new Same();",
      "console.log(isOne(new Counter()), typed == 1, absent == null, same == [same][0], isNone(new Tested()));",
    ],
    methods: {
      "Counter.valueOf": "used",
      "Typed.valueOf": "used",
      "Absent.valueOf": "dead",
      "Same.valueOf": "dead",
      "Tested.valueOf": "dead",
    },
  },
  {
    title: "a part of a literal that is handed over whole",
    main: [
      'class Sent { toJSON(): number { return 1; } toString(): string { return ""; } }',
      'class Named { toJSON(): number { return 1; } toString(): string { return ""; } }',
      'class Tested { toJSON(): number { return 1; } toString(): string { return ""; } }',
      "function write(named: unknown): string { return JSON.stringify({ named }); }",
      'function isText(x: unknown): boolean { return typeof x === "string"; }',
      "console.log(JSON.stringify([{ a: new Sent() }]), write(new Named()), isText([new Tested()]));",
    ],
    methods: {
      "Sent.toJSON": "used",
      "Sent.toString": "dead",
      "Named.toJSON": "used",
      "Named.toString": "dead",
      "Tested.toJSON": "dead",
      "Tested.toString": "dead",
    },
  },
  {
    title: "an array's own toLocaleString, and no other text",
    main: [
      'class Local { toLocaleString(): string { return ""; } }',
      'class Plain { toLocaleString(): string { return ""; } toString(): string { return ""; } }',
      "console.log([new Local()].toLocaleString(), `${new Plain()}`);",
    ],
    methods: {
      "Local.toLocaleString": "used",
      "Plain.toLocaleString": "dead",
      "Plain.toString": "used",
    },
  },
];

describe("a conversion method no line names", () => {
  it.each(CASES)("$title", ({ main, others, methods }) => {
    expect(fatesOf({ "main.ts": `${main.join("\n")}\n`, ...OUTSIDE, ...others })).toEqual(methods);
  });
});
