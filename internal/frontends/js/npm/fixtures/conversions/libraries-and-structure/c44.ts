import { ran } from "./ran.ts";
// constructor overloads
class M44 { readonly n = 1; toString() { return ran("M44"); } }
class T44 { readonly s: string; constructor(x: string); constructor(x: M44); constructor(x: unknown) { this.s = String(x); } }
export function run(): string { return new T44(new M44()).s + new T44("a").s; }
