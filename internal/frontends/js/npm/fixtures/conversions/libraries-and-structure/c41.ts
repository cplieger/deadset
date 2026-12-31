import { ran } from "./ran.ts";
// concat, spread push
interface P41 { readonly n: number }
class M41 { readonly n = 1; toString() { return ran("M41"); } }
class N41 { readonly n = 1; toString() { return ran("N41"); } }
class O41 { readonly n = 1; toString() { return ran("O41"); } }
export function run(): string { const xs: P41[] = []; const ys = xs.concat([new M41()]); xs.push(...[new N41()]); xs.splice(0, 0, new O41()); return ys.join() + xs.join(); }
