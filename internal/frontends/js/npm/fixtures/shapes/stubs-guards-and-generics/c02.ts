import { ran } from "./ran.ts";
// an interface is narrowed to one the class has a part of
interface Base02 { id(): number }
interface Full02 extends Base02 { extra(): void; rest(): void }
class Impl02 implements Base02 { id(): number { ran("Impl02.id"); return 1; } extra(): void { ran("Impl02.extra"); } spare(): void { ran("Impl02.spare"); } }
export function run(): void { const one: Base02 = new Impl02(); void one.id(); (one as Full02).extra(); }
