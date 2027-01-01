import { ran } from "./ran.ts";
// Object.create over a prototype
class Point09 { norm(): number { ran("Point09.norm"); return 1; } }
export function run(): void { const p = Object.create(Point09.prototype); p.norm(); }
