import { ran } from "./ran.ts";
// template method pattern: structural
interface P01 { readonly n: number }
class M01 { readonly n = 1; toString() { return ran("M01"); } }
class L01 { readonly n = 2; toString() { return ran("L01"); } }
class Report01 { total(): P01 { return new L01(); } print(): string { return `${this.total()}`; } }
class Invoice01 extends Report01 { override total(): P01 { return super.total().n > 5 ? super.total() : new M01(); } }
class Invoice01b extends Report01 { override total() { return new M01b(); } }
class M01b { readonly n = 1; toString() { return ran("M01b"); } }
export function run(): string { return new Report01().print() + new Invoice01().print() + new Invoice01b().print(); }
