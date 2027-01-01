import { ran } from "./ran.ts";
// messages: structured data with a class over it, revived by a table of classes
interface Shape04 { area(): number }
class Sq04 { readonly s: number; constructor(s: number) { this.s = s; } area(): number { ran("Sq04.area"); return this.s; } }
class Ci04 { readonly r: number; constructor(r: number) { this.r = r; } area(): number { ran("Ci04.area"); return this.r; } }
const kinds04 = { sq: Sq04, ci: Ci04 };
function revive04(j: string): Shape04 { const { k, v } = JSON.parse(j) as { k: keyof typeof kinds04; v: number }; return new kinds04[k](v); }
export function run(): number { return revive04('{"k":"sq","v":1}').area() + revive04('{"k":"ci","v":1}').area(); }
