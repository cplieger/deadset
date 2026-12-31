import { ran } from "./ran.ts";
// thrown, and caught by class
class E02 extends Error { readonly code = 1; override toString() { return ran("E02"); } }
export function run(): string { try { throw new E02("x"); } catch (e) { return e instanceof E02 ? String(e.code) : ""; } }
