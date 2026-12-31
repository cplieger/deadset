import { ran } from "./ran.ts";
// compared by identity, instanceof
class K73 { readonly k = 1; valueOf() { ran("K73"); return 1; } }
export function run(): string { const a = new K73(); const b: K73 | null = a; return String(a === b && a instanceof K73 && b != null); }
