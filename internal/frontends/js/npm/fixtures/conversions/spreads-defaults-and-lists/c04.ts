import { ran } from "./ran.ts";
// serialized inside a base class, held by the subclass
class M04 { readonly n = 1; toJSON() { return ran("M04.toJSON"); } }
class Doc04 { save(): string { return JSON.stringify(this); } copy(): string { return JSON.stringify({ ...this, at: 1 }); } }
class Bill04 extends Doc04 { readonly total: M04; constructor(t: M04) { super(); this.total = t; } }
export function run(): string { const b = new Bill04(new M04()); return b.save() + b.copy() + String(b.total.n); }
