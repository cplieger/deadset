import { ran } from "./ran.ts";
// a reducer over a union of actions
interface P07 { readonly n: number }
class M07 { readonly n = 1; toString() { return ran("M07.toString"); } }
type Action07 = { type: "set"; value: P07 } | { type: "clear" };
function reduce07(s: { value?: P07 }, a: Action07): { value?: P07 } { return a.type === "set" ? { ...s, value: a.value } : {}; }
export function run(): string { const acts: Action07[] = [{ type: "set", value: new M07() }]; return `${acts.reduce(reduce07, {}).value}`; }
