import { ran } from "./ran.ts";
// a generic class over JSON.stringify
class M02 { readonly n = 1; toJSON() { return ran("M02"); } }
class Store02<T> { #v: T; constructor(v: T) { this.#v = v; } set(v: T): void { this.#v = v; } dump(): string { return JSON.stringify(this.#v); } }
export function run(): string { const s = new Store02({ total: new M02() }); return s.dump(); }
