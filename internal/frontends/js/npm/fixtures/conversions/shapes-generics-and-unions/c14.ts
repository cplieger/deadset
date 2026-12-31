import { ran } from "./ran.ts";
// overload whose implementation takes a wider interface
interface P14 { readonly n: number }
class M14 { readonly n = 1; toString() { return ran("M14"); } }
class W14 { readonly n = 2; toString() { return ran("W14"); } }
function show14(x: M14, a: string): string;
function show14(x: W14, a: number): string;
function show14(x: P14, a: string | number): string { return `${x}${a}`; }
export function run(): string { return show14(new M14(), "a") + show14(new W14(), 1); }
