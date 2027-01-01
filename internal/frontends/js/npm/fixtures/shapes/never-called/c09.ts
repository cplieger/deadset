import { ran } from "./ran.ts";
// a decorated-free controller returned from a factory, compared and stored
class Session09 { readonly id = "s"; touch(): void { ran("Session09.touch"); } }
function make09(): Session09 { return new Session09(); }
export function run(): boolean { const a = make09(); const w = new WeakMap<Session09, number>([[a, 1]]); return w.has(a) && structuredClone(a.id) === "s"; }
