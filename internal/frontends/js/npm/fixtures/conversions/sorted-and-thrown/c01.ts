import { ran } from "./ran.ts";
// sorted by a comparator only
class K01 { readonly k: number; constructor(k: number) { this.k = k; } toString() { return ran("K01"); } }
export function run(): string { return String([new K01(2), new K01(1)].sort((a, b) => a.k - b.k)[0]?.k); }
