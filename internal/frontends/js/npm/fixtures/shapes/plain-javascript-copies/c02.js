import { ran } from "./ran.ts";
// a singleton kept in a let
let db02 = null;
class Db02 { query(s) { ran("Db02.query"); return s; } }
function connect02() { db02 = new Db02(); }
function get02() { return db02; }
export function run() { connect02(); get02().query("a"); }
