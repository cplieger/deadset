import { ran } from "./ran.ts";
// steps of a wizard named by a union
type Step09 = "intro" | "done";
class Wizard09 { intro(): void { ran("Wizard09.intro"); } done(): void { ran("Wizard09.done"); } go(s: Step09): void { this[s](); } }
export function run(): void { const w = new Wizard09(); w.go("intro"); w.go("done"); }
