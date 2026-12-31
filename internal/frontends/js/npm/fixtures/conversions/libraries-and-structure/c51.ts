import { ran } from "./ran.ts";
// optional callback parameter
interface P51 { readonly n: number }
class M51 { readonly n = 1; toString() { return ran("M51"); } }
type Handler51 = (p: P51) => string;
const handlers51 = new Map<string, Handler51>();
handlers51.set("a", (p) => `${p}`);
export function run(): string { return handlers51.get("a")?.(new M51()) ?? ""; }
