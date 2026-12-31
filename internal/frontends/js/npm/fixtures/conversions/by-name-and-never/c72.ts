import { ran } from "./ran.ts";
// only a field of it is logged
class K72 { readonly k = 1; toString() { return ran("K72"); } toJSON() { return ran("K72j"); } }
const all72: K72[] = [new K72()];
export function run(): string { console.log("k", all72[0]?.k ?? 0, all72.length); return JSON.stringify({ k: all72[0]?.k }); }
