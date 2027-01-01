import { ran } from "./ran.ts";
// JSON-RPC over a typed table of methods
interface Rpc08 { add(a: number, b: number): number; ping(): string }
class Server08 { add(a: number, b: number): number { ran("Server08.add"); return a + b; } ping(): string { return ran("Server08.ping"); } }
function handle08(s: Rpc08, msg: { method: string; params: unknown[] }): unknown { const f = (s as unknown as Record<string, (...a: unknown[]) => unknown>)[msg.method]; return f?.apply(s, msg.params); }
export function run(): void { const s = new Server08(); handle08(s, { method: "add", params: [1, 2] }); handle08(s, { method: "ping", params: [] }); }
