import { ran } from "./ran.ts";
abstract class A03 { abstract now(): number; }
class F03 { now(): number { ran("F03.now"); return 1; } }
let f03: (() => unknown) | undefined;
function bind03<T>(token: abstract new () => T, impl: new () => T): void { void token; f03 = () => new impl(); }
function get03<T>(token: abstract new () => T): T { void token; return f03?.() as T; }
export function run(): void { bind03(A03, F03); get03(A03).now(); }
