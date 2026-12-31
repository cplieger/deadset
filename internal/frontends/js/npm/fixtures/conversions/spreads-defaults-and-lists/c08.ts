import { ran } from "./ran.ts";
// comparison in a priority queue over T
class Prio08 { readonly n: number; constructor(n: number) { this.n = n; } valueOf(): number { ran("Prio08.valueOf"); return this.n; } }
class Heap08<T> { readonly #a: T[] = []; push(x: T): void { const i = this.#a.findIndex((y) => x < y); this.#a.splice(i < 0 ? this.#a.length : i, 0, x); } pop(): T | undefined { return this.#a.shift(); } }
export function run(): number { const h = new Heap08<Prio08>(); h.push(new Prio08(2)); h.push(new Prio08(1)); return h.pop()?.n ?? 0; }
