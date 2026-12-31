import { ran } from "./ran.ts";
import { sortBy } from "lib";
class M03 { readonly n: number; constructor(n: number) { this.n = n; } valueOf() { ran("M03"); return this.n; } }
export function run(): string { return sortBy([new M03(2), new M03(1)]).map((x) => x.n).join(); }
