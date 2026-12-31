import { ran } from "./ran.ts";
// overload whose implementation takes any
class M13 { readonly n = 1; toString() { return ran("M13"); } }
function show13(x: string): string;
function show13(x: M13): string;
function show13(x: any): string { return `${x}`; }
export function run(): string { return show13("a") + show13(new M13()); }
