import type { Envelope } from "runner-view";
import { ran } from "./ran.ts";
// a value of no type comes back inside a type of a package
class Job04 { run(): void { ran("Job04.run"); } }
export function run(): void { const saved: any = { current: new Job04() }; const view: Envelope = saved; view.current.run(); }
