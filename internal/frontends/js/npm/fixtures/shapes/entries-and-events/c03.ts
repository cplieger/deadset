import { ran } from "./ran.ts";
// an application event with a class in its detail
class Cart03 { total3(): number { ran("Cart03.total3"); return 1; } }
export function run(): void { const t = new EventTarget(); t.addEventListener("x", (e) => { (e as CustomEvent<Cart03>).detail.total3(); }); t.addEventListener("x", (e) => { const c = (e as CustomEvent).detail; c.total3(); }); t.dispatchEvent(new CustomEvent("x", { detail: new Cart03() })); }
