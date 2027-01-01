import { ran } from "./ran.ts";
// a base class whose type is unknown
import Legacy01 from "legacy";
class Panel01 extends Legacy01 { setup(): void { ran("Panel01.setup"); } }
export function run(): void { const p = new Panel01(); void p; }
