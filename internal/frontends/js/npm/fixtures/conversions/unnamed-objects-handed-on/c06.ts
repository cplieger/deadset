import { ran } from "./ran.ts";
// an anonymous list handed to a generic table
class M06 { readonly n = 1; toString() { return ran("M06"); } }
function csv06<R extends Record<string, unknown>>(rows: readonly R[]): string { return rows.map((r) => Object.values(r).map(String).join()).join("\n"); }
export function run(): string { const rows = [{ a: new M06() }]; return csv06(rows); }
