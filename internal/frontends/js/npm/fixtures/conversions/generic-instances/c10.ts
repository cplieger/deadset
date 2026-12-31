import { ran } from "./ran.ts";
// NonNullable, Exclude
class M10 { readonly n = 1; toString() { return ran("M10"); } }
function need10<T>(v: T | undefined): string { const w = v as NonNullable<T>; return `${w}`; }
function need10b<T>(v: T): string { if (v === null || v === undefined) { return ""; } return `${v}`; }
class N10 { readonly n = 1; toString() { return ran("N10"); } }
export function run(): string { return need10(new M10()) + need10b(new N10()); }
