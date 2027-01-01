import { ran } from "./ran.ts";
// locale texts and a date of one's own
class Price07 { readonly n = 1; toLocaleString(): string { return ran("Price07.toLocaleString"); } }
class Day07 extends Date { override toISOString(): string { return ran("Day07.toISOString"); } override toJSON(): string { return ran("Day07.toJSON"); } }
export function run(): string { return [new Price07()].toLocaleString() + JSON.stringify({ d: new Day07(1) }) + `${new Day07(1)}`; }
