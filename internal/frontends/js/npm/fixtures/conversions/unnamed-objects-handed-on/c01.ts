import { ran } from "./ran.ts";
// a generic wrapper over JSON.stringify, given a variable
class M01 { readonly n = 1; toJSON() { return ran("M01"); } }
class N01 { readonly n = 1; toJSON() { return ran("N01"); } }
class O01 { readonly n = 1; toJSON() { return ran("O01"); } }
function save01<T>(x: T): string { return JSON.stringify(x); }
function dto01() { return { total: new N01() }; }
export function run(): string { const o = { total: new M01() }; const xs = [1, 2].map((id) => ({ id, total: new O01() })); return save01(o) + save01(dto01()) + save01(xs); }
