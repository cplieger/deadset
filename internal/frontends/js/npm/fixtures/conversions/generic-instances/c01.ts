import { ran } from "./ran.ts";
// a class kept elsewhere: Readonly of a row given a class whose field is read by name
interface P01 { readonly n: number }
interface Row01 { total: P01 }
class M01 { readonly n = 1; toString() { return ran("M01"); } }
class Order01 { total: M01; constructor(total: M01) { this.total = total; } }
function show01(r: Readonly<Row01>): string { return `${r.total}`; }
export function run(): string { const o = new Order01(new M01()); return show01(o) + String(o.total.n); }
