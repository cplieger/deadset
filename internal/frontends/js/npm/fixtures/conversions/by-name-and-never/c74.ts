import { ran } from "./ran.ts";
// setTimeout closure and event handlers
class K74 { readonly k = 1; toString() { return ran("K74"); } }
export function run(): Promise<string> { const k = new K74(); return new Promise((resolve) => { setTimeout(() => { resolve(String(k.k)); }, 0); }); }
