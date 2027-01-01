import { ran } from "./ran.ts";
// a handler name put together on an interface with an index signature
class Handler10 { [k: string]: unknown; onSave(): void { ran("Handler10.onSave"); } fire(n: string): void { const f = this[`on${n}`]; if (typeof f === "function") { f.call(this); } } }
export function run(): void { new Handler10().fire("Save"); }
