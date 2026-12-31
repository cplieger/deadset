import { ran } from "./ran.ts";
// a type guard
interface P07 { readonly n: number }
class M07 { readonly n = 1; toString() { return ran("M07"); } }
function isP07(x: unknown): x is P07 { return typeof x === "object" && x !== null && "n" in x; }
export function run(): string { const x: M07 | string = JSON.parse("1") === 1 ? new M07() : "a"; if (isP07(x)) { return `${x}`; } return ""; }
