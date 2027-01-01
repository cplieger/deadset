import { ran } from "./ran.ts";
// an optional member chained, a null default, a switch
class Unit09 { readonly n = 1; toString(): string { return ran("Unit09.toString"); } }
interface Conf09 { readonly unit?: { readonly n: number } | null }
function label09(c?: Conf09): string { const u = c?.unit ?? "none"; switch (typeof u) { case "string": return u; default: return "in " + u; } }
export function run(): string { const c = { unit: new Unit09() }; return label09(c); }
