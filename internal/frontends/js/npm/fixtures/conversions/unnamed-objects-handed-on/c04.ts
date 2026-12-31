import { ran } from "./ran.ts";
// unknown, given a variable
class M04 { readonly n = 1; toJSON() { return ran("M04"); } }
function dump04(p: unknown): string { return JSON.stringify(p); }
export function run(): string { const o = { id: "a", total: new M04() }; return dump04(o); }
