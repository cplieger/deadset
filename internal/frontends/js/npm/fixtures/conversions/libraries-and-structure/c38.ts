import { ran } from "./ran.ts";
// destructuring assignment
interface P38 { readonly n: number }
class M38 { readonly n = 1; toString() { return ran("M38"); } }
class N38 { readonly n = 1; toString() { return ran("N38"); } }
export function run(): string { let a: P38; let b: P38; [a] = [new M38()]; ({ b } = { b: new N38() }); return `${a}${b}`; }
