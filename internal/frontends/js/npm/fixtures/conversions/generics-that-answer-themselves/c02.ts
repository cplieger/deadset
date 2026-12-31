import { ran } from "./ran.ts";
// a generic method of a generic class
class M02 { readonly n = 1; toString() { return ran("M02.toString"); } }
class Pair02<A> { readonly a: A; constructor(a: A) { this.a = a; } show<B>(b: B): string { return `${this.a}${b}`; } }
export function run(): void { new Pair02(1).show(new M02()); }
