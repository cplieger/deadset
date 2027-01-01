import { ran } from "./ran.ts";
// a generic visitor met by its shape
interface Visitor01<R> { num(n: Num01): R; add(n: Add01): R }
interface Expr01 { accept<R>(v: Visitor01<R>): R }
class Num01 { readonly v = 1; accept<R>(v: Visitor01<R>): R { ran("Num01.accept"); return v.num(this); } }
class Add01 { readonly l: Expr01; constructor(l: Expr01) { this.l = l; } accept<R>(v: Visitor01<R>): R { ran("Add01.accept"); return v.add(this); } }
class Show01 { num(n: Num01): string { ran("Show01.num"); return String(n.v); } add(n: Add01): string { ran("Show01.add"); return n.l.accept(this); } }
export function run(): void { const e: Expr01 = new Add01(new Num01()); e.accept(new Show01()); }
