import { ran } from "./ran.ts";
// class expression with a base
class Base06 { print(): string { return `${this}`; } }
const Derived06 = class extends Base06 { toString() { return ran("Derived06"); } };
export function run(): string { return new Derived06().print(); }
