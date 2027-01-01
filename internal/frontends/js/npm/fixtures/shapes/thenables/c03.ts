import { ran } from "./ran.ts";
// spread and for...of alone
class Bag03 { *[Symbol.iterator](): Generator<number> { ran("Bag03.[Symbol.iterator]"); yield 1; } }
class Sack03 { *[Symbol.iterator](): Generator<number> { ran("Sack03.[Symbol.iterator]"); yield 1; } }
export function run(): number { let t = [...new Bag03()].length; for (const x of new Sack03()) { t += x; } return t; }
