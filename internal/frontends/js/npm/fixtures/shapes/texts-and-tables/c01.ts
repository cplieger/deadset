import { ran } from "./ran.ts";
// a method nobody calls on classes over the standard library
class E01 extends Error { readonly a = 1; unused(): string { return "x"; } }
class B01 extends Map<string, number> { unused(): string { return "x"; } }
class C01 { readonly a = 1; unused(): string { return "x"; } }
export function run(): number { return new E01("a").a + new B01().size + new C01().a; }
