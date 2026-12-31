import { ran } from "./ran.ts";
// JavaScript classes, a callback and an options object
class M06 { constructor(n) { this.n = n; } toString() { return ran("M06"); } }
class N06 { constructor(n) { this.n = n; } toJSON() { return ran("N06"); } }
function draw06(o) { return "<" + o.title + ">"; }
function save06(o) { return JSON.stringify(o); }
export function run() { return draw06({ title: new M06(1) }) + save06({ total: new N06(1) }); }
