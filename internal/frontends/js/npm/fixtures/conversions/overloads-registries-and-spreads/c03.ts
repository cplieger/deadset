import { ran } from "./ran.ts";
// logical or
interface P03 { readonly n: number }
class M03 { readonly n = 1; toString() { return ran("M03"); } }
class N03 { readonly n = 1; toString() { return ran("N03"); } }
const none03: P03 = { n: 0 };
function pick03(p?: P03): string { return `${p ?? new M03()}`; }
function pick03b(p?: P03): string { const q = p ?? new N03(); return `${q}`; }
export function run(): string { return pick03() + pick03b() + pick03(none03); }
