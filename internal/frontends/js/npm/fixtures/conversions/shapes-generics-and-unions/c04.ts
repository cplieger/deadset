import { ran } from "./ran.ts";
// awaited type parameter
class M04 { readonly n = 1; toString() { return ran("M04"); } }
async function show04<T>(p: Promise<T>): Promise<string> { const v = await p; return `${v}`; }
export function run(): Promise<string> { return show04(Promise.resolve(new M04())); }
