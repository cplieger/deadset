import { ran } from "./ran.ts";
// generic base with a method over T
class A42<T> { show(v: T): string { return `${v}`; } }
class M42 { readonly n = 1; toString() { return ran("M42"); } }
class B42 extends A42<M42> {}
export function run(): string { return new B42().show(new M42()); }
