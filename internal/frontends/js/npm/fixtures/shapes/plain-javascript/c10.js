import { ran } from "./ran.ts";
// promises and callbacks
class Client10 { get(u) { ran("Client10.get"); return u; } post(u) { ran("Client10.post"); return u; } }
const load10 = () => new Promise((resolve) => { setTimeout(() => resolve(new Client10()), 0); });
export async function run() { const c = await load10(); c.get("a"); await load10().then((x) => x.post("b")); }
