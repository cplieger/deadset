import { ran } from "./ran.ts";
// a JavaScript file with JSDoc
class M35 { constructor() { this.n = 1; } toString() { return ran("M35"); } toJSON() { return ran("M35j"); } }
class Order35 { constructor() { this.total = new M35(); } }
/** @param {Order35} o */
function show35(o) { return `${o.total}` + JSON.stringify(o); }
export function run() { return show35(new Order35()); }
