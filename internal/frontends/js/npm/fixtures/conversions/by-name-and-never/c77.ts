import { ran } from "./ran.ts";
// an accessor typed wider
interface P77 { readonly n: number }
class M77 { readonly n = 1; toString() { return ran("M77"); } }
class Cell77 { #v: P77 = { n: 0 }; get value(): P77 { return this.#v; } set value(v: P77) { this.#v = v; } }
export function run(): string { const c = new Cell77(); c.value = new M77(); return `${c.value}`; }
