import { ran } from "./ran.ts";
import { http } from "lib";
class M07 { readonly n = 1; toJSON() { return ran("M07"); } }
class N07 { readonly n = 1; toJSON() { return ran("N07"); } }
export async function run(): Promise<string> { const config = { data: { total: new M07() } }; await http.post("u", config); await http.post("u", { data: new N07() }); return "x"; }
