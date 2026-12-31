import { ran } from "./ran.ts";
// generic class with a constraint
interface P40 { readonly n: number }
interface Row40 { cell(): P40 }
class M40 { readonly n = 1; toString() { return ran("M40"); } }
class PriceRow40 implements Row40 { cell() { return new M40(); } }
class Table40<R extends Row40> { readonly #rows: R[]; constructor(rows: R[]) { this.#rows = rows; } print() { return this.#rows.map((r) => `${r.cell()}`).join("|"); } }
export function run(): string { return new Table40([new PriceRow40()]).print(); }
