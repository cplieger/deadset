import { ran } from "./ran.ts";
// async generator, for await over a typed stream
interface P09 { readonly n: number }
class M09 { readonly n = 1; toString() { return ran("M09"); } }
async function* src09(): AsyncGenerator<P09> { yield new M09(); yield* more09(); }
async function* more09() { yield new N09(); }
class N09 { readonly n = 1; toString() { return ran("N09"); } }
export async function run(): Promise<string> { let s = ""; for await (const x of src09()) { s += x; } return s; }
