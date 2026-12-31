import { ran } from "./ran.ts";
// thrown and caught by class
class E70 extends Error { readonly code = 1; override toString() { return ran("E70"); } }
export function run(): string { try { throw new E70("x"); } catch (e) { return e instanceof E70 ? String(e.code) : ""; } }
