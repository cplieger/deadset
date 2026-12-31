import { ran } from "./ran.ts";
// an iterator helper chain and Array.from with a map
class M12 { readonly n = 1; toString() { return ran("M12"); } }
class N12 { readonly n = 1; toString() { return ran("N12"); } }
export function run(): string { const s = new Set([new M12()]); return Array.from(s, (x) => `${x}`).join() + [...new Map([["a", new N12()]]).entries()].join(); }
