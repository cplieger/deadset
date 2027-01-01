import { ran } from "./ran.ts";
// a type guard over unknown
interface Runnable05 { start(): void }
function isRunnable05(x: unknown): x is Runnable05 { return typeof x === "object" && x !== null && "start" in x; }
class Job05 { start(): void { ran("Job05.start"); } }
export function run(): void { const all: unknown[] = [new Job05(), 1]; for (const one of all) { if (isRunnable05(one)) { one.start(); } } }
