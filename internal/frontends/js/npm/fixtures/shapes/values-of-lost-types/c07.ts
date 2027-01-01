import { ran } from "./ran.ts";
// operations as unnamed subclasses
abstract class Op07 { abstract apply(a: number, b: number): number; static readonly Add = new (class extends Op07 { apply(a: number, b: number): number { ran("Op07.Add"); return a + b; } })(); }
export function run(): void { const ops: Op07[] = [Op07.Add]; ops[0]?.apply(1, 2); }
