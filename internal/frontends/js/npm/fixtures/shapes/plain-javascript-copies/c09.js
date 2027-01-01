import { ran } from "./ran.ts";
// events: an emitter of the program with rest arguments
class Emitter09 { constructor() { this.h = {}; } on(n, f) { (this.h[n] ||= []).push(f); return this; } emit(n, ...a) { for (const f of this.h[n] ?? []) { f(...a); } } }
class Payload09 { read() { ran("Payload09.read"); return 1; } }
export function run() { const e = new Emitter09(); e.on("x", (p) => p.read()); e.emit("x", new Payload09()); }
