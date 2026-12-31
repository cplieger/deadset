import { ran } from "./ran.ts";
// a list spread beside a wider value
interface P01 { readonly n: number }
class M01 { readonly n = 1; toString() { return ran("M01.toString"); } }
export function run(base: P01 = { n: 0 }): string { const ms = [new M01()]; const all = [...ms, base]; return all.join(); }
