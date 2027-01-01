import { ran } from "./ran.ts";
// callbacks of the program with an untyped function
class Conn04 { query(s) { ran("Conn04.query"); return s; } close() { ran("Conn04.close"); } }
function withConn04(f) { const c = new Conn04(); try { return f(c); } finally { c.close(); } }
export function run() { withConn04((c) => c.query("a")); }
