import { ran } from "./ran.ts";
// JSDoc typed
/** @typedef {{ readonly n: number }} P07 */
class M07 { n = 1; toString() { return ran("M07"); } }
/** @param {P07} p @returns {string} */
function show07(p) { return `${p}`; }
export function run() { return show07(new M07()); }
