import { ran } from "./ran.ts";
// arrow-function fields and getters named as conversion methods
class M02 { readonly n = 1; toString = () => ran("M02"); }
class N02 { readonly n = 1; get [Symbol.toPrimitive]() { return () => ran("N02"); } }
export function run(): string { return `${new M02()}${new N02()}`; }
