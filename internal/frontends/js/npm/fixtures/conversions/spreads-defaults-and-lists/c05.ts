import { ran } from "./ran.ts";
// a cache that hands back unknown
class M05 { readonly n = 1; toString() { return ran("M05.toString"); } }
const memo05 = new Map<string, unknown>();
function once05<T>(k: string, f: () => T): T { if (!memo05.has(k)) { memo05.set(k, f()); } return memo05.get(k) as T; }
export function run(): string { return `${once05("a", () => new M05())}`; }
