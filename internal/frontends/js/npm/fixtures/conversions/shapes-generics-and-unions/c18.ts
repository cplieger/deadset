import { ran } from "./ran.ts";
// inferred return type reduced by subtype
interface P18 { readonly n: number }
class M18 { readonly n = 1; toString() { return ran("M18"); } }
class L18 { readonly n = 1; toString() { return ran("L18"); } }
const label18: P18 = new L18();
function pick18(flag: boolean) { if (flag) { return new M18(); } return label18; }
export function run(): string { return `${pick18(true)}${pick18(false)}`; }
