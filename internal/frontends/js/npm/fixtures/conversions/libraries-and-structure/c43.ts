import { ran } from "./ran.ts";
// super(...)
interface P43 { readonly n: number }
class M43 { readonly n = 1; toString() { return ran("M43"); } }
class A43 { readonly s: string; constructor(x: P43) { this.s = `${x}`; } }
class B43 extends A43 { constructor() { super(new M43()); } }
export function run(): string { return new B43().s; }
