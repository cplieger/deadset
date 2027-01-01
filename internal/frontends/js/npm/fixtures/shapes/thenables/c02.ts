import { ran } from "./ran.ts";
// a thenable answered by an async function
class Later02 { readonly n = 1; then(ok: (r: string) => void): void { ran("Later02.then"); ok("a"); } }
async function get02(): Promise<unknown> { return new Later02(); }
export async function run(): Promise<void> { await get02(); }
