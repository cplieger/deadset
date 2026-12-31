import { ran } from "./ran.ts";
// a class that says more than the interface it is handed to
interface P04 { readonly id: string }
class M04 { readonly n = 1; toJSON() { return ran("M04"); } }
class O04 { readonly id = "a"; readonly total: M04; constructor(t: M04) { this.total = t; } }
function dump04(p: P04): string { return JSON.stringify(p); }
export function run(): string { const o = new O04(new M04()); return dump04(o) + String(o.total.n); }
