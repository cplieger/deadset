import { ran } from "./ran.ts";
// Intl, URLSearchParams, Date
class D09 extends Date { override valueOf(): number { ran("D09"); return super.valueOf(); } override toJSON(): string { return ran("D09j"); } }
export function run(): string { const a = new D09(1); const b = new D09(2); return String(a < b) + JSON.stringify({ a }); }
