import { ran } from "./ran.ts";
// interface instantiation: Page<T> given Page<M>
interface Page05<T> { readonly items: readonly T[] }
class M05 { readonly n = 1; toString() { return ran("M05"); } }
function load05(): Page05<M05> { return { items: [new M05()] }; }
function text05<T>(p: Page05<T>): string { return p.items.map((x) => `${x}`).join(); }
export function run(): string { return text05(load05()); }
