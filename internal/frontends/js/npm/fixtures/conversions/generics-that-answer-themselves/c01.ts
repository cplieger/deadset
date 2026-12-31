import { ran } from "./ran.ts";
// a generic method of a fluent class
class M01 { readonly n = 1; toString() { return ran("M01.toString"); } toJSON() { return ran("M01.toJSON"); } }
class Log01 { readonly out: string[] = []; line<T>(x: T): this { this.out.push(`${x}`); return this; } json<T>(x: T): this { this.out.push(JSON.stringify(x)); return this; } }
export function run(): void { new Log01().line(new M01()).json(new M01()); }
