import { ran } from "./ran.ts";
// typed notification over the names of an interface
interface Listener06 { onOpen(n: number): void; onClose(n: number): void }
class Ui06 implements Listener06 { onOpen(n: number): void { ran("Ui06.onOpen"); void n; } onClose(n: number): void { ran("Ui06.onClose"); void n; } }
class Source06 { readonly #l = new Set<Listener06>(); add(l: Listener06): void { this.#l.add(l); } emit<K extends keyof Listener06>(k: K, ...a: Parameters<Listener06[K]>): void { for (const l of this.#l) { (l[k] as (...x: unknown[]) => void)(...a); } } }
export function run(): void { const s = new Source06(); s.add(new Ui06()); s.emit("onOpen", 1); s.emit("onClose", 1); }
