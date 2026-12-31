import { ran } from "./ran.ts";
// an error printed
class E10 extends Error { override toString(): string { return ran("E10"); } toJSON() { return ran("E10j"); } }
export function run(): string { try { throw new E10("x"); } catch (e) { return `${e}` + JSON.stringify({ e }); } }
