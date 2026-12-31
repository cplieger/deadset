import { ran } from "./ran.ts";
// mutual recursion on an unknown parameter
class M19 { readonly n = 1; toString() { return ran("M19"); } }
function deeper19(v: unknown, depth: number): string { return show19(v, depth - 1); }
function show19(v: unknown, depth: number): string { if (depth > 0) { return deeper19(v, depth); } return `${v}`; }
export function run(): string { return show19("x", 1) + deeper19(new M19(), 2); }
