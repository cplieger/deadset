import { ran } from "./ran.ts";
// CustomEvent handed on as Event
class M21 { readonly n = 1; toString() { return ran("M21"); } }
export function run(): string { let s = ""; const t = new EventTarget(); t.addEventListener("x", (e) => { s = `${(e as CustomEvent).detail}`; }); t.dispatchEvent(new CustomEvent("x", { detail: new M21() })); return s; }
