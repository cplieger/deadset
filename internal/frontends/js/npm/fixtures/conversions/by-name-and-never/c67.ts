import { ran } from "./ran.ts";
// held by a serialized class only through a method
class K67 { readonly k = 1; toJSON() { return ran("K67"); } }
class O67 { readonly n = 1; key() { return new K67(); } }
export function run(): string { return JSON.stringify(new O67()) + String(new O67().key().k); }
