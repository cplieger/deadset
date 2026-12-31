import { ran } from "./ran.ts";
// a let that is widened
interface P08 { readonly n: number }
class M08 { readonly n = 1; toString() { return ran("M08"); } }
export function run(): string { let best: P08 | undefined; for (const m of [new M08()]) { best = m; } return `${best}`; }
