import { ran } from "./ran.ts";
// mixin
type Ctor47 = new (...args: any[]) => object;
class Base47 { show(): string { return `${this}`; } }
function Named47<T extends Ctor47>(base: T) { return class extends base { toString() { return ran("Named47"); } }; }
class M47 extends Named47(Base47) {}
export function run(): string { return new M47().show(); }
