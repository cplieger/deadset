import { ran } from "./ran.ts";
// defaults in an assignment that takes apart
interface P03 { readonly n: number }
class M03 { readonly n = 1; toString() { return ran("M03.toString"); } }
export function run(): string { let total: P03; const o: { total?: P03 } = {}; ({ total = new M03() } = o); return `${total}`; }
