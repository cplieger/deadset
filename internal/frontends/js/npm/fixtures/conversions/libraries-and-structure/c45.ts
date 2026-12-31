import { ran } from "./ran.ts";
// binding defaults
interface P45 { readonly n: number }
class M45 { readonly n = 1; toString() { return ran("M45"); } }
function show45({ total = new M45() }: { total?: P45 }): string { return `${total}`; }
export function run(): string { return show45({}); }
