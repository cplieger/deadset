import { ran } from "./ran.ts";
// a generic interface implemented by an object literal
class M05 { readonly n = 1; toString() { return ran("M05"); } }
interface Codec05<T> { encode(v: T): string }
const plain05 = <T>(): Codec05<T> => ({ encode: (v) => `${v}` });
export function run(): string { const c = plain05<M05>(); return c.encode(new M05()); }
