import { ran } from "./ran.ts";
// one generic, inferred from a concrete alias of it
type Result04<T> = { ok: true; value: T } | { ok: false; error: string };
class M04 { readonly n = 1; toString() { return ran("M04"); } }
function load04(): Result04<M04> { return { ok: true, value: new M04() }; }
function text04<T>(r: Result04<T>): string { return r.ok ? `${r.value}` : r.error; }
export function run(): string { return text04(load04()); }
