import { ran } from "./ran.ts";
// await in a generic retry helper
class M09 { readonly n = 1; toString() { return ran("M09"); } }
async function retry09<T>(make: () => Promise<T>, log: (s: string) => void): Promise<T> { const v = await make(); log(`got ${v}`); return v; }
export async function run(): Promise<string> { let s = ""; const v = await retry09(async () => new M09(), (x) => { s = x; }); return s + String(v.n); }
