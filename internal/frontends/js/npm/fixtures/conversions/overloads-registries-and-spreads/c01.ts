import { ran } from "./ran.ts";
// Iterable of a class's own
class M01 { readonly n = 1; toString() { return ran("M01"); } }
class Basket01 implements Iterable<M01> { readonly items: M01[] = [new M01()]; [Symbol.iterator](): Iterator<M01> { return this.items.values(); } }
function join01<T>(xs: Iterable<T>): string { let s = ""; for (const x of xs) { s += `${x}`; } return s; }
export function run(): string { return join01(new Basket01()); }
