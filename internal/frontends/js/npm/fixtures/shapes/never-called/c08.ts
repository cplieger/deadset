import { ran } from "./ran.ts";
// a container of the program's own
class Pool08<T> { readonly #a: T[] = []; put(x: T): void { this.#a.push(x); } size(): number { return this.#a.length; } }
class Conn08 { readonly n = 1; ping(): void { ran("Conn08.ping"); } }
export function run(): number { const p = new Pool08<Conn08>(); p.put(new Conn08()); return p.size(); }
