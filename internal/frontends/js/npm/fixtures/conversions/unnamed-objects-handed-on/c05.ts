import { ran } from "./ran.ts";
// record of unknown, given a variable
class M05 { readonly n = 1; toJSON() { return ran("M05"); } }
function log05(msg: string, data: Record<string, unknown>): string { return msg + JSON.stringify(data); }
export function run(): string { const o = { id: "a", total: new M05() }; return log05("x", o); }
