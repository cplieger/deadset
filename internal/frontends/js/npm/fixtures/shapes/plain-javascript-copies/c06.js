import { ran } from "./ran.ts";
// a list of the module, filled by a function
const list06 = [];
export function add06(x) { list06.push(x); }
class Rule06 { check(v) { ran("Rule06.check"); return v; } }
export function run() { add06(new Rule06()); return list06.every((r) => r.check(1)); }
