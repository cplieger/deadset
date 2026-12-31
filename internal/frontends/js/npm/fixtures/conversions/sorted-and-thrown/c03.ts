import { ran } from "./ran.ts";
// an error that is made and never thrown or converted
class E03 extends Error { readonly code = 1; override toString() { return ran("E03"); } }
export function run(): string { return String(new E03("x").code); }
