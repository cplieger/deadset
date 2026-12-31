import { ran } from "./ran.ts";
// object literal methods and object types
type T75 = { readonly n: number; toString(): string };
const a75: T75 = { n: 1, toString() { return ran("a75"); } };
export function run(): string { return `${a75}`; }
