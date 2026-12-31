import { ran } from "./ran.ts";
// a library function that asks for { toString(): string }
import { label } from "lib";
class M34 { readonly n = 1; toString() { return ran("M34"); } }
export function run(): string { return label(new M34()); }
