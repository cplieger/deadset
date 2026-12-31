import { ran } from "./ran.ts";
// Remix' data
import { data } from "lib";
class M33 { readonly n = 1; toJSON() { return ran("M33"); } }
export function run(): string { return data({ total: new M33() }).body; }
