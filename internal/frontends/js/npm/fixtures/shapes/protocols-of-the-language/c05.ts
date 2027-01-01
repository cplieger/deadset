import { ran } from "./ran.ts";
// a proxy handler, an event listener object
class Guard05 { get(t: object, k: string | symbol): unknown { ran("Guard05.get"); return Reflect.get(t, k); } has(t: object, k: string | symbol): boolean { ran("Guard05.has"); return Reflect.has(t, k); } }
class Click05 { handleEvent(e: Event): void { ran("Click05.handleEvent"); void e; } }
export function run(): void { const p = new Proxy({ a: 1 }, new Guard05()); void p.a; void ("a" in p); const t = new EventTarget(); t.addEventListener("x", new Click05()); t.dispatchEvent(new Event("x")); }
