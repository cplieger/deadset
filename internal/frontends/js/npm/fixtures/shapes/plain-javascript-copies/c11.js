import { ran } from "./ran.ts";
// JSDoc: an imported typedef, a cast, a template
/** @template T @typedef {{ get(k: string): T | undefined, set(k: string, v: T): void }} Cache11 */
class Lru11 { constructor() { this.m = new Map(); } get(k) { ran("Lru11.get"); return this.m.get(k); } set(k, v) { ran("Lru11.set"); this.m.set(k, v); } }
/** @param {{ cache: Cache11<number> }} deps */
function sum11({ cache }) { cache.set("a", 1); return cache.get("a"); }
/** @type {Cache11<number>} */
const shared11 = new Lru11();
export function run() { sum11({ cache: shared11 }); }
