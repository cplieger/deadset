import { ran } from "./ran.ts";
// inherited generic interface
interface Cell03<T> { readonly value: T }
class M03 { readonly n = 1; toString() { return ran("M03"); } }
class MCell03 implements Cell03<M03> { readonly value: M03; constructor(v: M03) { this.value = v; } }
interface Tagged03 extends Cell03<M03> { readonly tag: string }
function show03<T>(c: Cell03<T>): string { return `${c.value}`; }
export function run(): string { const t: Tagged03 = { tag: "a", value: new M03() }; return show03(t) + show03(new MCell03(new M03())); }
