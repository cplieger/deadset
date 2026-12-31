import { ran } from "./ran.ts";
// ambient class with a declared field
interface P50 { readonly n: number }
class M50 { readonly n = 1; toString() { return ran("M50"); } }
interface View50 { readonly total: P50 }
function render50(v: Partial<View50>): string { return v.total === undefined ? "" : `${v.total}`; }
class Order50 { readonly total = new M50(); }
export function run(): string { return render50(new Order50()); }
