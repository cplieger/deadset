import { ran } from "./ran.ts";
interface A02 { now(): number }
class F02 { now(): number { ran("F02.now"); return 1; } }
const m02 = new Map<string, () => unknown>();
function bind02<T>(impl: new () => T): void { m02.set("a", () => new impl()); }
function get02<T>(): T { return m02.get("a")?.() as T; }
export function run(): void { bind02(F02); get02<A02>().now(); }
