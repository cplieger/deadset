import { ran } from "./ran.ts";
// a formatter table by kind; a class given to a type of formatting functions
class Dur04 { readonly ms = 1; toString(): string { return ran("Dur04.toString"); } }
interface Row04 { readonly name: string; readonly took: { readonly ms: number } }
const fmt04: { readonly [K in keyof Row04]: (v: Row04[K]) => string } = { name: (v) => v, took: (v) => `${v}` };
export function run(): string { const r: Row04 = { name: "a", took: new Dur04() }; return (Object.keys(fmt04) as (keyof Row04)[]).map((k) => (fmt04[k] as (v: unknown) => string)(r[k])).join(); }
