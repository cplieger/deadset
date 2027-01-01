import { ran } from "./ran.ts";
// a thenable that is only awaited
class Query01 { readonly n = 1; then(ok: (r: string) => void): void { ran("Query01.then"); ok("a"); } }
export async function run(): Promise<void> { await new Query01(); }
