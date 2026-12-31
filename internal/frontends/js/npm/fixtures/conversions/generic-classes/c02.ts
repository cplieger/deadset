import { ran } from "./ran.ts";
// the same, serialized
class M02 { readonly n = 1; toJSON() { return ran("M02"); } }
class Cache02<V> { readonly #m = new Map<string, V>(); set(k: string, v: V): void { this.#m.set(k, v); } dump(): string { return JSON.stringify([...this.#m.values()]); } }
export function run(): string { const c = new Cache02<{ total: M02 }>(); c.set("a", { total: new M02() }); return c.dump(); }
