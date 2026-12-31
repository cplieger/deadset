import { ran } from "./ran.ts";
// Promise.all, structuredClone-free, awaited
class K71 { readonly k = 1; toJSON() { return ran("K71"); } }
export async function run(): Promise<string> { const [a, b] = await Promise.all([Promise.resolve(new K71()), new K71()]); return String(a.k + b.k); }
