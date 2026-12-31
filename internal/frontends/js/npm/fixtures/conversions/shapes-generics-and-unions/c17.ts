import { ran } from "./ran.ts";
// array literal reduced by subtype
interface P17 { readonly n: number }
class M17 { readonly n = 1; toString() { return ran("M17"); } }
class L17 { readonly n = 1; toString() { return ran("L17"); } }
const label17: P17 = new L17();
export function run(): string { const xs = [new M17(), label17]; return xs.join(","); }
