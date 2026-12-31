import { ran } from "./ran.ts";
// sorted with a comparator, filtered, mapped
class K69 { readonly k: number; constructor(k: number) { this.k = k; } toString() { return ran("K69"); } }
export function run(): string { return [new K69(2), new K69(1)].sort((a, b) => a.k - b.k).filter((x) => x.k > 0).map((x) => x.k).join(); }
