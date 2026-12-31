import { ran } from "./ran.ts";
// an object literal handed to an interface that says less
interface P03 { readonly id: string }
class M03 { readonly n = 1; toJSON() { return ran("M03"); } }
function dump03(p: P03): string { return JSON.stringify(p); }
export function run(): string { const o = { id: "a", total: new M03() }; return dump03(o); }
