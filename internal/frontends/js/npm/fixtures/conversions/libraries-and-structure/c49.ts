import { ran } from "./ran.ts";
// generic for...in over T
class M49 { readonly n = 1; toString() { return ran("M49"); } }
function query49<T extends object>(o: T): string { const parts: string[] = []; for (const key in o) { parts.push(`${key}=${o[key]}`); } return parts.join("&"); }
export function run(): string { return query49({ total: new M49() }); }
