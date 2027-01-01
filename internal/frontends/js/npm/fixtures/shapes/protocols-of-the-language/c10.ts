import { ran } from "./ran.ts";
// a comparable of the program
class Money10 { readonly n = 1; compareTo(o: Money10): number { ran("Money10.compareTo"); return this.n - o.n; } }
interface Comparable10<T> { compareTo(o: T): number }
function max10<T extends Comparable10<T>>(xs: readonly T[]): T | undefined { return xs.reduce<T | undefined>((a, b) => (a === undefined || b.compareTo(a) > 0 ? b : a), undefined); }
export function run(): void { max10([new Money10(), new Money10()]); }
