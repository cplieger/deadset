import { ran } from "./ran.ts";
// a memoizing decorator function and a curried formatter
interface P11 { readonly n: number }
class M11 { readonly n = 1; toString() { return ran("M11"); } }
const curry11 = <A, B>(f: (a: A) => B) => (a: A): B => f(a);
const show11 = curry11((p: P11) => `${p}`);
export function run(): string { return show11(new M11()); }
