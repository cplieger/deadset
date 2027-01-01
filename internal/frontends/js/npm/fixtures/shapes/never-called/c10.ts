import { ran } from "./ran.ts";
// a builder with a step nobody uses, promise and events
class Req10 { readonly h: string[] = []; header(k: string): this { this.h.push(k); return this; } timeout(): this { ran("Req10.timeout"); return this; } async send(): Promise<number> { return this.h.length; } }
export async function run(): Promise<number> { const r = new Req10().header("a"); const all = await Promise.all([r.send()]); return all.length; }
