import { ran } from "./ran.ts";
// a class never converted, beside a converted one
class M66 { readonly n = 1; toString() { return ran("M66"); } }
class K66 { readonly k = 1; toString() { return ran("K66"); } }
export function run(): string { return `${new M66()}` + String(new K66().k); }
