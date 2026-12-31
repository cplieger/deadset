import { ran } from "./ran.ts";
// getter read by a computed name
class M61 { readonly n = 1; toString() { return ran("M61"); } }
class O61 { readonly total = new M61(); get display() { return `${this.total}`; } }
function read61(o: any, key: string): string { return String(o[key]); }
export function run(): string { return read61(new O61(), "display"); }
