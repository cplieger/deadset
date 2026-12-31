import { ran } from "./ran.ts";
// assertion on a conversion of a member's lookup
class M08 { readonly n = 1; toString() { return ran("M08"); } }
class O08 { readonly total: M08 = new M08(); readonly tax: M08 = new M08(); }
function get08<K extends keyof O08>(o: O08, k: K): string { return `${o[k]}`; }
export function run(): string { const o = new O08(); return get08(o, "total") + String(o.total.n + o.tax.n); }
