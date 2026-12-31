import { ran } from "./ran.ts";
// a conversion method on an intersection and a brand
class M10 { readonly n = 1; toString() { return ran("M10"); } }
type Tagged10<T> = T & { readonly tag: string };
function tag10<T extends object>(x: T, tag: string): Tagged10<T> { return Object.assign(x, { tag }); }
export function run(): string { return `${tag10(new M10(), "a")}`; }
