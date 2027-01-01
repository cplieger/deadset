import { ran } from "./ran.ts";
// an any elsewhere that names the same method
class Task04 { readonly id = 1; cancel(): void { ran("Task04.cancel"); } }
function raw04(x: any): number { return typeof x.cancel === "function" ? 1 : 0; }
const seen04: unknown[] = [];
export function run(): number { const t = new Task04(); seen04.push(t); return raw04({ a: 1 }) + t.id + seen04.length; }
