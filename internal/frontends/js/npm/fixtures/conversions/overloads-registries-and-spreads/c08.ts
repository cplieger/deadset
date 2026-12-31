import { ran } from "./ran.ts";
// Object.assign into a class's own fields
interface P08 { readonly n: number }
class M08 { readonly n = 1; toString() { return ran("M08"); } }
class V08 { total: P08 = { n: 0 }; constructor(init: Partial<V08>) { Object.assign(this, init); } show(): string { return `${this.total}`; } }
export function run(): string { const i = { total: new M08() }; return new V08(i).show(); }
