import { ran } from "./ran.ts";
// comparisons and arithmetic by valueOf
class M80 { readonly n: number; constructor(n: number) { this.n = n; } valueOf() { ran("M80"); return this.n; } }
interface Ord80 { valueOf(): number }
function max80<T extends Ord80>(xs: readonly T[]): T | undefined { return xs.reduce<T | undefined>((a, b) => (a === undefined || b > a ? b : a), undefined); }
export function run(): string { return String(max80([new M80(1), new M80(2)])?.n); }
