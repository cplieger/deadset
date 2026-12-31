import { ran } from "./ran.ts";
// a static inherited toString, a class in a registry
class A03 { static toString() { return ran("A03"); } }
class B03 extends A03 {}
const reg03: readonly (typeof A03)[] = [B03];
export function run(): string { return reg03.map((c) => `${c}`).join(); }
