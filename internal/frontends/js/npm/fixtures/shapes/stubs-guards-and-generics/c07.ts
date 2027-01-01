import { ran } from "./ran.ts";
// what a loop declares by using is disposed of, and a list pattern asks for an iterator
class Item07 { [Symbol.dispose](): void { ran("Item07.[Symbol.dispose]"); } }
class Both07 { [Symbol.dispose](): void { ran("Both07.[Symbol.dispose]"); } [Symbol.asyncDispose](): Promise<void> { ran("Both07.[Symbol.asyncDispose]"); return Promise.resolve(); } }
class Pair07 { *[Symbol.iterator](): Generator<number> { ran("Pair07.[Symbol.iterator]"); yield 1; yield 2; } }
function sum([left = 0, right = 0]: Pair07): number { return left + right; }
export function run(): void {
  for (using item of [new Item07()]) { void item; }
  { using both = new Both07(); void both; }
  void sum(new Pair07());
}
