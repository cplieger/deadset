import { ran } from "./ran.ts";
// template method pattern with a field
interface P22 { readonly n: number }
class M22 { readonly n = 1; toString() { return ran("M22"); } }
class L22 { readonly n = 1; toString() { return ran("L22"); } }
abstract class Report22 { protected abstract readonly total: P22; print(): string { return `${this.total}`; } }
class Invoice22 extends Report22 { protected readonly total = new M22(); }
export function run(): string { return new Invoice22().print() + String(new L22()); }
