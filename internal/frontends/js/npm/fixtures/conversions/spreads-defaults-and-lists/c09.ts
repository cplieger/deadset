import { ran } from "./ran.ts";
// a query string from entries, a set joined, a class with its own join
class Id09 { readonly n = 1; toString() { return ran("Id09.toString"); } }
class Tag09 { readonly n = 1; toString() { return ran("Tag09.toString"); } }
export function run(): string { const q = Object.entries({ id: new Id09() }).map((kv) => kv.join("=")).join("&"); return q + [...new Set([new Tag09()])].map(String).join(); }
