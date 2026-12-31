import { ran } from "./ran.ts";
// a generic reducer store
interface P07 { readonly n: number }
class M07 { readonly n = 1; toString() { return ran("M07"); } }
function store07<S>(init: S): { get(): S; set(s: S): void; show(): string } { let s = init; return { get: () => s, set: (v) => { s = v; }, show: () => `${s}` }; }
export function run(): string { const st = store07<P07 | undefined>(undefined); st.set(new M07()); return st.show(); }
