import { ran } from "./ran.ts";
// a message built by an error of the program
class Path10 { readonly p = ["a"]; toString() { ran("Path10.toString"); return this.p.join("."); } }
class ParseError10 extends Error { readonly path: Path10; constructor(m: string, path: Path10) { super(`${m} at ${path}`); this.path = path; } }
export function run(): string { try { throw new ParseError10("bad", new Path10()); } catch (e) { return e instanceof ParseError10 ? String(e.path.p.length) : ""; } }
