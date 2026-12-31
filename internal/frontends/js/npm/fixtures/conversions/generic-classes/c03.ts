import { ran } from "./ran.ts";
// a generic container filled through a field
class M03 { readonly n = 1; toString() { return ran("M03"); } }
class Box03<T> { value: T | undefined; text(): string { return `${this.value}`; } }
export function run(): string { const b = new Box03<M03>(); b.value = new M03(); return b.text(); }
