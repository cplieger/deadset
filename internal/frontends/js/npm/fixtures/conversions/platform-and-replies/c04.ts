import { ran } from "./ran.ts";
import { template } from "lib";
class M04 { readonly n = 1; toString() { return ran("M04"); } }
const hello04 = template("hi ${total}");
export function run(): string { const data = { total: new M04() }; return hello04(data); }
