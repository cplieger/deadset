import { ran } from "./ran.ts";
// Readonly of an interface, a variable given
interface P11 { readonly n: number }
interface Row11 { total: P11 }
class M11 { readonly n = 1; toString() { return ran("M11"); } }
function show11(r: Readonly<Row11>): string { return `${r.total}`; }
export function run(): string { const r = { total: new M11() }; return show11(r); }
