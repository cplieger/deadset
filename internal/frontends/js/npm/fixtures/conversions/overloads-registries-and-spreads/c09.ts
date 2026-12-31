import { ran } from "./ran.ts";
// a spread of props into a typed function
interface P09 { readonly n: number }
class M09 { readonly n = 1; toString() { return ran("M09"); } }
function card09(p: { title: P09; sub?: string }): string { return `${p.title}`; }
export function run(): string { const base = { title: new M09() }; return card09({ ...base, sub: "x" }); }
