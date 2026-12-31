import { ran } from "./ran.ts";
// alias generic: same declaration of the property
type Box07<T> = { value: T };
class M07 { readonly n = 1; toString() { return ran("M07"); } }
function show07<T>(b: Box07<T>): string { return `${b.value}`; }
export function run(): string { const b: Box07<M07> = { value: new M07() }; return show07(b); }
