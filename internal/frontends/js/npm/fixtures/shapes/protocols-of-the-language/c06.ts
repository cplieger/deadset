import { ran } from "./ran.ts";
// subclasses of the standard library whose overrides it calls
class Loud06<T> extends Set<T> { override add(v: T): this { ran("Loud06.add"); return super.add(v); } override has(v: T): boolean { ran("Loud06.has"); return super.has(v); } }
class Bus06 extends EventTarget { override dispatchEvent(e: Event): boolean { ran("Bus06.dispatchEvent"); return super.dispatchEvent(e); } }
function fire06(t: EventTarget): void { t.dispatchEvent(new Event("x")); }
export function run(): void { const l = new Loud06([1]); new Set([1]).isSubsetOf(l); fire06(new Bus06()); }
