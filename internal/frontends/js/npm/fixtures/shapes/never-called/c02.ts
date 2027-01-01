import { ran } from "./ran.ts";
// an interface's method nobody calls
interface Runner02 { go(): void; halt(): void }
class Car02 { go(): void { ran("Car02.go"); } halt(): void { ran("Car02.halt"); } }
function drive02(r: Runner02): void { r.go(); }
export function run(): void { drive02(new Car02()); }
