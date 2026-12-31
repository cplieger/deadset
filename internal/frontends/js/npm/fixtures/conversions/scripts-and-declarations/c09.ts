import { ran } from "./ran.ts";
// a rest of an object, a clone by spread with a method kept
interface Row09 { readonly id: string; readonly total: { readonly n: number } }
class M09 { readonly n = 1; toString() { return ran("M09"); } }
function strip09<T extends { id: string }>(r: T): Omit<T, "id"> { const { id, ...rest } = r; void id; return rest; }
export function run(): string { const r = { id: "a", total: new M09() }; const s = strip09(r); return `${s.total}`; }
