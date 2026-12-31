import { ran } from "./ran.ts";
// a tagged template of the program
class M13 { readonly n = 1; toString() { return ran("M13"); } }
function html13(s: TemplateStringsArray, ...v: M13[]): string { return s.map((x, i) => x + (v[i] ?? "")).join(""); }
function html13b(s: TemplateStringsArray, ...v: readonly N13[]): string { return s.map((x, i) => x + (v[i] ?? "")).join(""); }
interface N13 { readonly n: number }
class O13 { readonly n = 1; toString() { return ran("O13"); } }
export function run(): string { return html13`a${new M13()}b` + html13b`a${new O13()}b`; }
