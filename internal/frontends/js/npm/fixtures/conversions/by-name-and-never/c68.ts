import { ran } from "./ran.ts";
// put into a Map and a Set, read back by field
class K68 { readonly k = 1; toString() { return ran("K68"); } toJSON() { return ran("K68j"); } }
export function run(): string { const m = new Map<string, K68>(); m.set("a", new K68()); const s = new Set([new K68()]); let t = 0; for (const x of m.values()) { t += x.k; } for (const x of s) { t += x.k; } return String(t); }
