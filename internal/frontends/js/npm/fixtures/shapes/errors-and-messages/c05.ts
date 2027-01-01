import { ran } from "./ran.ts";
// AsyncLocalStorage's shape: a store of the program with a run and a get
class Scope05<T> { #v: T | undefined; run<R>(v: T, f: () => R): R { this.#v = v; try { return f(); } finally { this.#v = undefined; } } get(): T { if (this.#v === undefined) { throw new Error("none"); } return this.#v; } }
interface Span05 { end(): void }
class RealSpan05 { end(): void { ran("RealSpan05.end"); } }
const scope05 = new Scope05<{ readonly span: Span05 }>();
export function run(): void { scope05.run({ span: new RealSpan05() }, () => { scope05.get().span.end(); }); }
