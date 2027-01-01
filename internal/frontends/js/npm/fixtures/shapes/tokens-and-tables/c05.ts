import { ran } from "./ran.ts";
// a service locator typed by a map of names
interface Services05 { clock: { now(): number }; log: { info(s: string): void } }
class F05 { now(): number { ran("F05.now"); return 1; } }
class L05 { info(s: string): void { ran("L05.info"); void s; } }
class Locator05 { readonly #m: Partial<Services05> = {}; set<K extends keyof Services05>(k: K, v: Services05[K]): void { this.#m[k] = v; } get<K extends keyof Services05>(k: K): Services05[K] { const v = this.#m[k]; if (v === undefined) { throw new Error(k); } return v; } }
export function run(): void { const l = new Locator05(); l.set("clock", new F05()); l.set("log", new L05()); l.get("clock").now(); l.get("log").info("a"); }
