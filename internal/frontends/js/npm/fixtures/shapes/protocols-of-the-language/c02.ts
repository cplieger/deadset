import { ran } from "./ran.ts";
// a hand-written iterator class
class RangeIter02 { #i = 0; next(): { done: boolean; value: number } { ran("RangeIter02.next"); this.#i += 1; return { done: this.#i > 2, value: this.#i }; } return(): { done: boolean; value: number } { ran("RangeIter02.return"); return { done: true, value: 0 }; } }
class Range02 { [Symbol.iterator]() { ran("Range02.[Symbol.iterator]"); return new RangeIter02(); } }
export function run(): void { for (const x of new Range02()) { if (x > 0) { break; } } }
