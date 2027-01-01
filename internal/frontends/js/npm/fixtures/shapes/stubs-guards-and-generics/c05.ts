import { ran } from "./ran.ts";
// a guard finds a member that was put on the value later
interface Entry05 { id: number }
interface Ready05 extends Entry05 { ready: true; run(): void }
class Job05 { id = 1; run(): void { ran("Job05.run"); } }
function isReady(entry: Entry05): entry is Ready05 { return "ready" in entry && entry.ready === true; }
function execute(entry: Entry05): void { if (isReady(entry)) { entry.run(); } }
export function run(): void { const job = new Job05(); Object.assign(job, { ready: true }); execute(job); }
