import { ran } from "./ran.ts";
// disposables
class Lock03 { [Symbol.dispose](): void { ran("Lock03.[Symbol.dispose]"); } }
class Conn03 { async [Symbol.asyncDispose](): Promise<void> { ran("Conn03.[Symbol.asyncDispose]"); } }
export async function run(): Promise<void> { { using l = new Lock03(); void l; } { await using c = new Conn03(); void c; } }
