import { ran } from "./ran.ts";
// the same without Readonly
interface P02 { readonly n: number }
interface Row02 { total: P02 }
class M02 { readonly n = 1; toString() { return ran("M02"); } }
class Order02 { total: M02; constructor(total: M02) { this.total = total; } }
function show02(r: Row02): string { return `${r.total}`; }
export function run(): string { const o = new Order02(new M02()); return show02(o) + String(o.total.n); }
