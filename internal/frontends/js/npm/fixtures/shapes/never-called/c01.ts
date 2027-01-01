import { ran } from "./ran.ts";
// a type alias's method nobody calls
type Runner01 = { go(): void; halt(): void };
class Car01 { go(): void { ran("Car01.go"); } halt(): void { ran("Car01.halt"); } }
function drive01(r: Runner01): void { r.go(); }
export function run(): void { drive01(new Car01()); }
