import { ran } from "./ran.ts";
// Reflect.get with a name, a value handed through setTimeout
class Gate02 { unlatch(): void { ran("Gate02.unlatch"); } }
export async function run(): Promise<void> { await new Promise<void>((ok) => { setTimeout((g: any) => { g.unlatch(); ok(); }, 0, new Gate02()); }); }
