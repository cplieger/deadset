import { ran } from "./ran.ts";
// a middleware that is an object or a function; options merged over defaults
type Mw11 = ((n: number) => number) | { handle(n: number): number };
class Double11 { handle(n: number): number { ran("Double11.handle"); return n * 2; } }
interface Opts11 { readonly mw: readonly Mw11[]; readonly clock: { now(): number } }
class Tick11 { now(): number { ran("Tick11.now"); return 1; } }
const defaults11: Opts11 = { mw: [], clock: Date };
function serve11(o: Partial<Opts11>): number { const all = { ...defaults11, ...o }; return all.mw.reduce((n, m) => (typeof m === "function" ? m(n) : m.handle(n)), all.clock.now()); }
export function run(): void { const o = { mw: [new Double11()], clock: new Tick11() }; serve11(o); }
