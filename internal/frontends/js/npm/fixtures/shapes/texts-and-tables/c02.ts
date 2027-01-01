import { ran } from "./ran.ts";
// numbers: Math over a list, a sum over T, an index
class Cm02 { readonly n = 3; valueOf(): number { ran("Cm02.valueOf"); return this.n; } }
function sum02(xs: readonly { valueOf(): number }[]): number { return xs.reduce<number>((a, b) => a + Number(b), 0); }
export function run(): number { return sum02([new Cm02()]) + Math.max(...([new Cm02()] as unknown as number[])); }
