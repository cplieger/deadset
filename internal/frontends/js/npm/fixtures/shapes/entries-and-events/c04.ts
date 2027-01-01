import { ran } from "./ran.ts";
// the event's detail under an interface of the listener
interface Summed04 { sum4(): number }
class Cart04 { sum4(): number { ran("Cart04.sum4"); return 1; } }
export function run(): void { const t = new EventTarget(); t.addEventListener("x", (e) => { (e as CustomEvent<Summed04>).detail.sum4(); }); t.dispatchEvent(new CustomEvent("x", { detail: new Cart04() })); }
