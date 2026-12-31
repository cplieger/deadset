import { ran } from "./ran.ts";
// an interface that says less, given a variable
interface P03 { readonly id: string }
class M03 { readonly n = 1; toJSON() { return ran("M03"); } }
function dump03(p: P03): string { return JSON.stringify(p); }
export function run(): string { const total = new M03(); const o = { id: "a", total }; return dump03(o); }
