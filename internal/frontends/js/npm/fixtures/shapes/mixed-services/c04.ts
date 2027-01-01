import { ran } from "./ran.ts";
class D04 { ping4(): void { ran("D04.ping4"); } }
const rec04: Record<string, any> = {};
export function run(): void { rec04["d"] = new D04(); rec04["d"].ping4(); }
