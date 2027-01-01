import { ran } from "./ran.ts";
// a factory of factories kept as Function, and a lazy import in a loop
interface P06 { load(): void }
class X06 { load(): void { ran("X06.load"); } }
const lazy06: Record<string, () => Promise<{ default: new () => P06 }>> = { x: async () => ({ default: X06 }) };
export async function run(): Promise<void> { for (const k of Object.keys(lazy06)) { const m = await lazy06[k]?.(); if (m !== undefined) { new m.default().load(); } } }
