import { ran } from "./ran.ts";
// conditional reduced by subtype as an argument
interface P16 { readonly n: number }
class M16 { readonly n = 1; toString() { return ran("M16"); } }
class L16 { readonly n = 1; toString() { return ran("L16"); } }
const label16: P16 = new L16();
function show16(p: P16): string { return `${p}`; }
export function run(flag = true): string { return show16(flag ? new M16() : label16) + show16(label16); }
