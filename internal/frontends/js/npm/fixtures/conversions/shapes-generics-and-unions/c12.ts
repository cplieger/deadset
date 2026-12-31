import { ran } from "./ran.ts";
// Record of literal keys, a variable given
interface P12 { readonly n: number }
class M12 { readonly n = 1; toString() { return ran("M12"); } }
export function run(): string { const r = { total: new M12() }; const row: Record<"total", P12> = r; return `${row.total}`; }
