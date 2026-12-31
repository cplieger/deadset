import { ran } from "./ran.ts";
// a thrown class that is no Error
class E04 { readonly code = 1; toString() { return ran("E04"); } }
export function run(): string { try { throw new E04(); } catch (e) { return e instanceof E04 ? String(e.code) : ""; } }
