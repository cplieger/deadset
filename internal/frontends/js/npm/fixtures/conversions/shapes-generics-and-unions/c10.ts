import { ran } from "./ran.ts";
// subclass of Array
class M10 { readonly n = 1; toString() { return ran("M10"); } }
class List10 extends Array<M10> {}
export function run(): string { const l = new List10(); l.push(new M10()); return l.join(","); }
