import { ran } from "./ran.ts";
// indexed access inside a generic
class M03 { readonly n = 1; toString() { return ran("M03"); } }
function show03<T, K extends keyof T>(o: T, k: K): string { return `${o[k]}`; }
export function run(): string { return show03({ total: new M03() }, "total"); }
