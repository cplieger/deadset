import { ran } from "./ran.ts";
// a generic container of the program, filled through a method
class M01 { readonly n = 1; toString() { return ran("M01"); } }
class Stack01<T> { readonly #xs: T[] = []; push(v: T): void { this.#xs.push(v); } text(): string { return this.#xs.join(); } }
export function run(): string { const s = new Stack01<M01>(); s.push(new M01()); return s.text(); }
