import { ran } from "./ran.ts";
// generic function with a serialized alias
type Wrap06<T> = { data: T };
class M06 { readonly n = 1; toJSON() { return ran("M06"); } }
function make06(): Wrap06<M06> { return { data: new M06() }; }
function send06<T>(w: Wrap06<T>): string { return JSON.stringify(w.data); }
export function run(): string { return send06(make06()); }
