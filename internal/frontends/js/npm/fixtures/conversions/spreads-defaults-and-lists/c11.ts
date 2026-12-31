import { ran } from "./ran.ts";
// an accumulating getter and a lazy field
class Vec11 { readonly x = 1; toString() { return ran("Vec11.toString"); } }
class Body11 { #v: Vec11 | undefined; get v(): Vec11 { return (this.#v ??= new Vec11()); } }
function trace11<T extends object, K extends keyof T>(o: T, ...ks: K[]): string { return ks.map((k) => `${String(k)}=${o[k]}`).join(); }
export function run(): string { const b = new Body11(); return trace11(b, "v") + String(b.v.x); }
