import { ran } from "./ran.ts";
// the token names a class of its own
abstract class A04 { abstract now(): number; }
class F04 { now(): number { ran("F04.now"); return 1; } }
const m04 = new Map<unknown, unknown>();
function get04<T>(token: abstract new () => T): T { return m04.get(token) as T; }
export function run(): void { m04.set(A04, new F04()); get04(A04).now(); }
