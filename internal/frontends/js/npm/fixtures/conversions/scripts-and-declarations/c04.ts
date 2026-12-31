import { ran } from "./ran.ts";
// a rest parameter and a tuple
interface P04 { readonly n: number }
class M04 { readonly n = 1; toString() { return ran("M04"); } }
class N04 { readonly n = 1; toString() { return ran("N04"); } }
function all04(...xs: P04[]): string { return xs.join(); }
function pair04([a, b]: readonly [string, P04]): string { return a + b; }
export function run(): string { const t = ["x", new N04()] as const; return all04(new M04()) + pair04(t); }
