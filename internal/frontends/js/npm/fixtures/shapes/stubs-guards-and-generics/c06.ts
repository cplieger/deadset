import { ran } from "./ran.ts";
// a member of any type is called once it is found to be a function
interface Box06 { run: {} }
class Job06 { run(): void { ran("Job06.run"); } }
function execute(box: Box06): void { if (typeof box.run === "function") { box.run(); } }
export function run(): void { execute(new Job06()); }
