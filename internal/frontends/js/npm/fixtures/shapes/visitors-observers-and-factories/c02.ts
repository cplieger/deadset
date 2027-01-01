import { ran } from "./ran.ts";
// weak references to observers, and a repository of T
interface Observer02 { update(n: number): void }
class Chart02 { update(n: number): void { ran("Chart02.update"); void n; } }
class Subject02 { readonly #o: WeakRef<Observer02>[] = []; attach(o: Observer02): void { this.#o.push(new WeakRef(o)); } emit(n: number): void { for (const r of this.#o) { r.deref()?.update(n); } } }
export function run(): void { const c = new Chart02(); const s = new Subject02(); s.attach(c); s.emit(1); }
