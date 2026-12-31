import { ran } from "./ran.ts";
// enum-keyed table, a namespace, a satisfies
const K10 = { A: "a" } as const; type K10 = "a";
interface P10 { readonly n: number }
export function run(): string { const t = { [K10.A]: new M10() } satisfies Record<K10, P10>; const u: Record<K10, P10> = t; return `${u[K10.A]}`; }
class M10 { readonly n = 1; toString() { return ran("M10"); } }
