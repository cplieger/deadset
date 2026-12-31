import { ran } from "./ran.ts";
import { logger } from "lib";
class M06 { readonly n = 1; toJSON() { return ran("M06"); } }
class N06 { readonly n = 1; toJSON() { return ran("N06"); } }
class O06 { readonly n = 1; toJSON() { return ran("O06"); } }
export function run(): string { const meta = { total: new M06() }; logger.info("a", meta); logger.info("b", { total: new N06() }); logger.child({ total: new O06() }); return "x"; }
