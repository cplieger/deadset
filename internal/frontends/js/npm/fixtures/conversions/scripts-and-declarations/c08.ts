import { ran } from "./ran.ts";
// a private field typed by a union alias, a map of handlers
interface P08 { readonly n: number }
class M08 { readonly n = 1; toString() { return ran("M08"); } }
type Cell08 = string | P08 | undefined;
class Grid08 { readonly #c = new Map<string, Cell08>(); put(k: string, c: Cell08): this { this.#c.set(k, c); return this; } text(): string { return [...this.#c].map(([k, v]) => `${k}:${v ?? ""}`).join(); } }
export function run(): string { return new Grid08().put("a", new M08()).text(); }
