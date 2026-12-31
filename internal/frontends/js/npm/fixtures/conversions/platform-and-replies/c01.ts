import { ran } from "./ran.ts";
import { c } from "lib";
class M01 { readonly n = 1; toJSON() { return ran("M01"); } }
class N01 { readonly n = 1; toJSON() { return ran("N01"); } }
export function run(): string { const o = { total: new N01() }; return String(c.json({ total: new M01() }).status + c.json(o, 201).status); }
