import { ran } from "./ran.ts";
// one generic is given data and a method
interface Slot03<T> { run: T }
class Job03 { run(): void { ran("Job03.run"); } }
function show(slot: Slot03<string>): void { void slot.run; }
function execute(slot: Slot03<() => void>): void { slot.run(); }
export function run(): void { show({ run: "idle" }); execute(new Job03()); }
