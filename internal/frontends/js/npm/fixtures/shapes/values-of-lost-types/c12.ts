import { ran } from "./ran.ts";
// a typed variable filled from any
interface Theme12 { color(): string }
const cache12: Record<string, any> = {};
class Dark12 { color(): string { return ran("Dark12.color"); } }
export function run(): void { cache12["t"] = new Dark12(); const t: Theme12 = cache12["t"]; t.color(); }
