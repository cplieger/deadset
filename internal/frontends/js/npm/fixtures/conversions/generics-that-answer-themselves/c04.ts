import { ran } from "./ran.ts";
// a generic method that hands on to an interface
interface Go04 { go(): void }
class X04 { go(): void { ran("X04.go"); } }
class Bus04 { readonly #a: Go04[] = []; with<T extends Go04>(x: T): this { this.#a.push(x); return this; } fire(): this { for (const a of this.#a) { a.go(); } return this; } }
export function run(): void { new Bus04().with(new X04()).fire(); }
