import { ran } from "./ran.ts";
// a generic result unwrapped through a callback
interface P06 { readonly n: number }
class M06 { readonly n = 1; toString() { return ran("M06.toString"); } }
class Option06<T> { readonly #v: T | undefined; constructor(v?: T) { this.#v = v; } map<U>(f: (v: T) => U): Option06<U> { return this.#v === undefined ? new Option06<U>() : new Option06(f(this.#v)); } or(d: T): T { return this.#v ?? d; } }
export function run(): string { const zero: P06 = { n: 0 }; const o: Option06<P06> = new Option06(1).map(() => new M06()); return `${o.or(zero)}`; }
