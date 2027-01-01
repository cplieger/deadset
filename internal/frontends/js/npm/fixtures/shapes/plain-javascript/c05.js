import { ran } from "./ran.ts";
// JSDoc types: an interface by typedef, implements, generics
/** @typedef {{ run(): void, stop?: () => void }} Job05 */
class Sync05 { run() { ran("Sync05.run"); } stop() { ran("Sync05.stop"); } }
/** @param {Job05[]} jobs */
function all05(jobs) { for (const j of jobs) { j.run(); j.stop?.(); } }
/** @template T @param {T} x @returns {T} */
function keep05(x) { return x; }
export function run() { all05([keep05(new Sync05())]); }
