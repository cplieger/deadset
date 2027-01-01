import { ran } from "./ran.ts";
// a hierarchy with hooks and an untyped collection
class Shape09 { constructor(o) { Object.assign(this, o); } area() { return 0; } toRow() { return [this.label(), this.area()]; } label() { return "s"; } }
class Circle09 extends Shape09 { area() { ran("Circle09.area"); return this.r * this.r; } label() { ran("Circle09.label"); return "c"; } }
export function run() { const all = [["c", { r: 1 }]].map(([, o]) => new Circle09(o)); all.map((s) => s.toRow()); }
