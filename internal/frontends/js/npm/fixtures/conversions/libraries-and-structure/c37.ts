import { ran } from "./ran.ts";
// yield*
interface P37 { readonly n: number }
class M37 { readonly n = 1; toString() { return ran("M37"); } }
function* inner37() { yield new M37(); }
function* outer37(): Generator<P37> { yield* inner37(); }
export function run(): string { let s = ""; for (const x of outer37()) { s += `${x}`; } return s; }
