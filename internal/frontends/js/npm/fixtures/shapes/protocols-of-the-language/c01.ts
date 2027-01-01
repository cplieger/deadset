import { ran } from "./ran.ts";
// a thenable query builder
class Query01 { readonly parts: string[] = []; where(s: string): this { this.parts.push(s); return this; } then(ok: (r: string) => void): void { ran("Query01.then"); ok(this.parts.join()); } }
export async function run(): Promise<void> { await (new Query01().where("a") as unknown as Promise<string>); await new Query01().where("b"); }
