import { ran } from "./ran.ts";
// a rejected promise and an abort reason
class Stop03 { why(): string { return ran("Stop03.why"); } }
interface Why03 { why(): string }
export async function run(): Promise<void> { const c = new AbortController(); c.abort(new Stop03()); (c.signal.reason as Why03).why(); await Promise.reject(new Stop03()).catch((e: Why03) => e.why()); }
