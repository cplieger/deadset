import { ran } from "./ran.ts";
// response made with fetch's own Response.json and Object.entries
class M08 { readonly n = 1; toJSON() { return ran("M08"); } }
class N08 { readonly n = 1; toString() { return ran("N08"); } }
export function run(): string { const f = { total: new N08() }; return String(Response.json({ total: new M08() }).status) + Object.entries(f).map(([k, v]) => `${k}=${v}`).join("&"); }
