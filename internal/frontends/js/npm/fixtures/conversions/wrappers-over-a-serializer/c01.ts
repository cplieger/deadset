import { ran } from "./ran.ts";
// a generic wrapper over JSON.stringify, given an object literal
class M01 { readonly n = 1; toJSON() { return ran("M01"); } }
class N01 { readonly n = 1; toJSON() { return ran("N01"); } }
class O01 { readonly n = 1; toJSON() { return ran("O01"); } }
function save01<T>(x: T): string { return JSON.stringify(x); }
interface Row01 { total: N01 }
export function run(): string { const r: Row01 = { total: new N01() }; const xs = [{ total: new O01() }]; return save01({ total: new M01() }) + save01(r) + save01(xs); }
