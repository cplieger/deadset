import { ran } from "./ran.ts";
// an abstract factory by constructor type
interface P11 { readonly n: number }
class M11 { readonly n = 1; toString() { return ran("M11"); } }
function make11(C: new () => P11): string { return `${new C()}`; }
export function run(): string { return make11(M11); }
