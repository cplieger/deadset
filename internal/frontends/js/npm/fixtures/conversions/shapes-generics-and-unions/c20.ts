import { ran } from "./ran.ts";
// field typed by the constructor's assignment
class M20 { readonly n = 1; toJSON() { return ran("M20"); } }
class Order20 { total; constructor() { this.total = new M20(); } }
export function run(): string { return JSON.stringify(new Order20()); }
