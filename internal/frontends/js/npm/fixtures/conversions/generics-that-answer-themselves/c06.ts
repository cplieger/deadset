import { ran } from "./ran.ts";
// a table whose generic method makes a column
class M06 { readonly n = 1; toString() { return ran("M06.toString"); } }
class Table06<R> { readonly #r: readonly R[]; readonly #c: ((r: R) => string)[] = []; constructor(r: readonly R[]) { this.#r = r; } col<V>(get: (r: R) => V, fmt: (v: V) => string = String): this { this.#c.push((r) => fmt(get(r))); return this; } print(): string { return this.#r.map((r) => this.#c.map((c) => c(r)).join("|")).join("\n"); } }
export function run(): void { new Table06([{ total: new M06() }]).col((r) => r.total).print(); }
