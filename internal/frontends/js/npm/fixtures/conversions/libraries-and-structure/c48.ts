import { ran } from "./ran.ts";
// structural parameter with a toString of its own
class M48 { readonly n = 1; toString() { return ran("M48"); } }
function label48(x: { toString(): string }): string { return x.toString(); }
export function run(): string { return label48(new M48()); }
