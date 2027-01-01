import { ran } from "./ran.ts";
// a visitor by a name put together
class Printer06 { print(n) { const f = this["print" + n.type]; return f ? f.call(this, n) : ""; } printCall(n) { ran("Printer06.printCall"); return n.type; } printName(n) { ran("Printer06.printName"); return n.type; } }
export function run() { const p = new Printer06(); p.print({ type: "Call" }); p.print({ type: "Name" }); }
