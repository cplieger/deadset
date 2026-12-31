import { ran } from "./ran.ts";
// chart options from a variable
import { chart } from "lib";
class M39 { readonly n = 1; toJSON() { return ran("M39"); } }
export function run(): string { const series = [{ name: "a", data: [new M39()] }]; return chart({ series }); }
