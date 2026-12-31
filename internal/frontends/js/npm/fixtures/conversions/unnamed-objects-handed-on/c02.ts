import { ran } from "./ran.ts";
// a generic class over JSON.stringify, given a variable
class M02 { readonly n = 1; toJSON() { return ran("M02"); } }
class Store02<T> { readonly #v: T; constructor(v: T) { this.#v = v; } dump(): string { return JSON.stringify(this.#v); } }
export function run(): string { const o = { total: new M02() }; return new Store02(o).dump(); }
