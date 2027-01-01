import { ran } from "./ran.ts";
// a set-like object, an iterator made from one
class Bits09 { readonly size = 1; has(n: number): boolean { ran("Bits09.has"); return n === 1; } keys(): Iterator<number> { ran("Bits09.keys"); return [1].values(); } }
class Count09 { #n = 0; next(): IteratorResult<number> { ran("Count09.next"); this.#n += 1; return this.#n > 2 ? { done: true, value: undefined } : { done: false, value: this.#n }; } }
export function run(): void { new Set([1, 2]).intersection(new Bits09()); new Set([1]).union(new Bits09()); Iterator.from(new Count09()).toArray(); }
