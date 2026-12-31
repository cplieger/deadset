import { ran } from "./ran.ts";
// NextResponse.json
import { Reply } from "lib";
class M31 { readonly n = 1; toJSON() { return ran("M31"); } }
export function GET31() { return Reply.json({ total: new M31() }); }
export function run(): string { return String(GET31().status); }
