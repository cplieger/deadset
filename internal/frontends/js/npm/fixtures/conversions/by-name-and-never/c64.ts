import { ran } from "./ran.ts";
// Readonly, a class given
interface P64 { readonly n: number }
interface Row64 { total: P64 }
class M64 { readonly n = 1; toString() { return ran("M64"); } }
class Order64 { total = new M64(); }
function show64(r: Readonly<Row64>): string { return `${r.total}`; }
export function run(): string { return show64(new Order64()); }
