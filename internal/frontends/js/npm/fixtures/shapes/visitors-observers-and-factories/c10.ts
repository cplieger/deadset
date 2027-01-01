import { ran } from "./ran.ts";
// a function as a component, and a class as one
interface View10 { render(): string }
type Comp10<P> = (new (p: P) => View10) | ((p: P) => string);
function h10<P>(C: Comp10<P>, p: P): string { return C.prototype?.render !== undefined ? new (C as new (p: P) => View10)(p).render() : (C as (p: P) => string)(p); }
class Card10 { readonly t: string; constructor(p: { t: string }) { this.t = p.t; } render(): string { return ran("Card10.render"); } }
export function run(): void { h10(Card10, { t: "a" }); h10((p: { t: string }) => p.t, { t: "b" }); }
