import { ran } from "./ran.ts";
// reduce with a wider seed
interface P07 { readonly n: number }
class M07 { readonly n: number; constructor(n: number) { this.n = n; } toString() { return ran("M07"); } }
export function run(): string { const zero: P07 = { n: 0 }; const top = [new M07(1), new M07(2)].reduce((a, b) => (b.n > a.n ? b : a), zero); return `${top}`; }
