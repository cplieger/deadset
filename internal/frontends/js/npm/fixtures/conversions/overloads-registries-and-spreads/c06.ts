import { ran } from "./ran.ts";
// typeof const object as a registry
class M06 { readonly n = 1; toString() { return ran("M06"); } }
const reg06 = { a: new M06(), b: new M06() } as const;
function get06(k: keyof typeof reg06): string { return `${reg06[k]}`; }
export function run(): string { return get06("a"); }
