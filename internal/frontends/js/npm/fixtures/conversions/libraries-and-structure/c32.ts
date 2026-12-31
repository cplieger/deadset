import { ran } from "./ran.ts";
// Hono's c.json
import { ctx } from "lib";
class M32 { readonly n = 1; toJSON() { return ran("M32"); } }
export function run(): string { return String(ctx.json({ total: new M32() }).status); }
