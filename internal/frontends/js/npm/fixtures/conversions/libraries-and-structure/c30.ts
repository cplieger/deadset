import { ran } from "./ran.ts";
// a library's options object, handed over as a variable
import { send } from "lib";
class M30 { readonly n = 1; toJSON() { return ran("M30"); } }
class M30b { readonly n = 1; toJSON() { return ran("M30b"); } }
export async function run(): Promise<string> { const options = { url: "u", body: new M30() }; return (await send(options)) + (await send({ url: "v", json: { a: new M30b() } })); }
