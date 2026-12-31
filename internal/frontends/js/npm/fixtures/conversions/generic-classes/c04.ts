import { ran } from "./ran.ts";
// typed events with a map of payloads
class M04 { readonly n = 1; toString() { return ran("M04"); } }
interface Events04 { paid: M04 }
class Bus04<E> { readonly last: string[] = []; emit<K extends keyof E>(k: K, p: E[K]): void { this.last.push(`${String(k)} ${p}`); } }
export function run(): string { const b = new Bus04<Events04>(); b.emit("paid", new M04()); return b.last.join(); }
