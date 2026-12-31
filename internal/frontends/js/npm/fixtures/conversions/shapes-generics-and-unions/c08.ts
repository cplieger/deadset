import { ran } from "./ran.ts";
// class extends an instantiated generic, handed to a generic function
class Box08<T> { readonly value: T; constructor(value: T) { this.value = value; } }
class M08 { readonly n = 1; toString() { return ran("M08"); } }
class MBox08 extends Box08<M08> { constructor() { super(new M08()); } }
function show08<T>(b: Box08<T>): string { return `${b.value}`; }
export function run(): string { return show08(new MBox08()); }
