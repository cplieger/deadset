import { ran } from "./ran.ts";
// a promise that rejects with it, a value given by a timer
class E02 { why(): string { return ran("E02.why"); } }
class F02 { tick(): void { ran("F02.tick"); } }
export async function run(): Promise<void> { await Promise.reject(new E02()).catch((e) => e.why()); await new Promise<void>((ok) => { setTimeout((f: any) => { f.tick(); ok(); }, 0, new F02()); }); }
