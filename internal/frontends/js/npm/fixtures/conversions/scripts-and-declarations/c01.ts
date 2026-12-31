import { ran } from "./ran.ts";
// a program's own ambient declaration, implemented in JavaScript
import { fmt } from "./fmt01.js";
class M01 { readonly n = 1; toString() { return ran("M01"); } }
class N01 { readonly n = 1; toString() { return ran("N01"); } }
export function run(): string { return fmt(new M01(), { total: new N01() }); }
