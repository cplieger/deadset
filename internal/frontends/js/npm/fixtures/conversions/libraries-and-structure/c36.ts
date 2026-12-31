import { ran } from "./ran.ts";
// a library class whose options carry the rows
import { Table } from "lib";
class M36 { readonly n = 1; toString() { return ran("M36"); } }
export function run(): string { const rows = [{ total: new M36() }]; return new Table({ rows }).print(); }
