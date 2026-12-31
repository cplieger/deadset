import { ran } from "./ran.ts";
// extends keyof with constraint on data
interface Named07 { readonly name: { readonly n: number } }
class M07 { readonly n = 1; toString() { return ran("M07"); } }
class U07 { readonly name = new M07(); }
function sortBy07<T extends Named07>(xs: readonly T[]): string { return [...xs].map((x) => `${x.name}`).join(); }
export function run(): string { const u = new U07(); return sortBy07([u]) + String(u.name.n); }
