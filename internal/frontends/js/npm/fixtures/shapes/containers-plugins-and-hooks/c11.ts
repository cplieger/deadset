import { ran } from "./ran.ts";
// static side as a factory interface
interface Codec11 { readonly type: string; decode(s: string): string }
class Json11 { static readonly type = "json"; static decode(s: string): string { return ran("Json11.decode") + s; } }
const codecs11 = new Map<string, Codec11>([[Json11.type, Json11]]);
export function run(): void { codecs11.get("json")?.decode("a"); }
