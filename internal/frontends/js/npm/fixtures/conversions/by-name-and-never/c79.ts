import { ran } from "./ran.ts";
// inferred from a callback
class M79 { readonly n = 1; toString() { return ran("M79"); } }
function memo79<T>(make: () => T): () => T { let v: T | undefined; return () => (v ??= make()); }
const get79 = memo79(() => new M79());
export function run(): string { return `${get79()}`; }
