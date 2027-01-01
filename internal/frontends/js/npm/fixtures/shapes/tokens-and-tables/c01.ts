import { ran } from "./ran.ts";
interface A01 { now(): number }
class F01 { now(): number { ran("F01.now"); return 1; } }
const l01: unknown[] = [];
function bind01<T>(impl: new () => T): void { l01.push(new impl()); }
function get01<T>(): T { return l01[0] as T; }
export function run(): void { bind01(F01); get01<A01>().now(); }
