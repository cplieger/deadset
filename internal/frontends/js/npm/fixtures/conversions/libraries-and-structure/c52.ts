import { ran } from "./ran.ts";
// typed event map
class M52 { readonly n = 1; toString() { return ran("M52"); } }
interface Events52 { paid: M52 }
class Bus52<E> { readonly #on = new Map<keyof E, ((p: never) => void)[]>(); on<K extends keyof E>(k: K, fn: (p: E[K]) => void): void { this.#on.set(k, [...(this.#on.get(k) ?? []), fn]); } emit<K extends keyof E>(k: K, p: E[K]): string { return `${p}`; } }
export function run(): string { const b = new Bus52<Events52>(); b.on("paid", () => {}); return b.emit("paid", new M52()); }
