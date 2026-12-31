import { ran } from "./ran.ts";
// own iterable handed to Iterable<T>
class M09 { readonly n = 1; toString() { return ran("M09"); } }
class Basket09 { *[Symbol.iterator]() { yield new M09(); } }
function join09<T>(xs: Iterable<T>): string { let s = ""; for (const x of xs) { s += `${x}`; } return s; }
export function run(): string { return join09(new Basket09()); }
