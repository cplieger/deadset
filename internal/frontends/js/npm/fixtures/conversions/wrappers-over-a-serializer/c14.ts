import { ran } from "./ran.ts";
// a class generic with a default, extended twice
class Base14<T = string> { readonly v: T; constructor(v: T) { this.v = v; } text(): string { return `${this.v}`; } }
class Mid14<U> extends Base14<U[]> {}
class M14 { readonly n = 1; toString() { return ran("M14"); } }
class Leaf14 extends Mid14<M14> {}
export function run(): string { return new Leaf14([new M14()]).text(); }
