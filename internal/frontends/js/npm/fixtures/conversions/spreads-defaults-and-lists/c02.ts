import { ran } from "./ran.ts";
// a default of a parameter typed by its context
interface P02 { readonly n: number }
class M02 { readonly n = 1; toString() { return ran("M02.toString"); } }
const fmt02: (p?: P02) => string = (p = new M02()) => `${p}`;
export function run(): string { return fmt02(); }
