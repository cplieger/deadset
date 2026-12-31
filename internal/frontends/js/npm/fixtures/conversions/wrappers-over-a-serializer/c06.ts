import { ran } from "./ran.ts";
// the inferred result of a function with two returns, with a class and null
interface P06 { readonly n: number }
class M06 { readonly n = 1; toString() { return ran("M06"); } }
const base06: P06 = { n: 0 };
const pick06 = (i: number) => (i > 0 ? new M06() : base06);
export function run(): string { return `${pick06(1)}`; }
