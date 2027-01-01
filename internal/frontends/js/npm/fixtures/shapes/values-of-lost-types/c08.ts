import { ran } from "./ran.ts";
// a mixin that overrides, seen through its base
type Ctor08<T> = new (...args: any[]) => T;
class Record08 { save(): void { this.before(); } before(): void {} }
const Timed08 = <C extends Ctor08<Record08>>(Base: C) => class Timed extends Base { override before(): void { ran("Timed.before"); } };
class Invoice08 extends Timed08(Record08) {}
export function run(): void { const r: Record08 = new Invoice08(); r.save(); }
