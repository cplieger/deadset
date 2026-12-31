import { ran } from "./ran.ts";
// an async callback's result
interface P05 { readonly n: number }
class M05 { readonly n = 1; toString() { return ran("M05"); } }
async function with05<T>(f: () => Promise<T>): Promise<T> { return await f(); }
export async function run(): Promise<string> { const p = await with05<P05>(async () => new M05()); return `${p}`; }
