import { ran } from "./ran.ts";
// Partial of an interface, a variable given
interface P63 { readonly n: number }
interface Row63 { total: P63 }
class M63 { readonly n = 1; toString() { return ran("M63"); } }
function show63(r: Partial<Row63>): string { return `${r.total}`; }
export function run(): string { const r = { total: new M63() }; return show63(r); }
