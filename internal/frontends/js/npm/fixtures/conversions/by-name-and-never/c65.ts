import { ran } from "./ran.ts";
// Pick, a class given
interface P65 { readonly n: number }
interface Row65 { total: P65; other: string }
class M65 { readonly n = 1; toString() { return ran("M65"); } }
class Order65 { total = new M65(); other = "x"; }
function show65(r: Pick<Row65, "total">): string { return `${r.total}`; }
export function run(): string { return show65(new Order65()); }
