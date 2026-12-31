import { ran } from "./ran.ts";
// conditional reduced by subtype
interface P15 { readonly n: number }
class M15 { readonly n = 1; toString() { return ran("M15"); } }
class L15 { readonly n = 1; toString() { return ran("L15"); } }
const label15: P15 = new L15();
function show15(p: P15): string { return `${p}`; }
export function run(flag = true): string { return `${flag ? new M15() : label15}`+ show15(label15); }
