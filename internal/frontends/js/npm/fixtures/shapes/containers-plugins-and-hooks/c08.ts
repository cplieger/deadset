import { ran } from "./ran.ts";
// dispatch by a name put together
type Kind08 = "Add" | "Num";
interface Node08 { readonly kind: Kind08 }
class Eval08 { visit(n: Node08): number { return this[`visit${n.kind}`](n); } visitAdd(n: Node08): number { ran("Eval08.visitAdd"); void n; return 1; } visitNum(n: Node08): number { ran("Eval08.visitNum"); void n; return 1; } }
export function run(): void { const e = new Eval08(); e.visit({ kind: "Add" }); e.visit({ kind: "Num" }); }
