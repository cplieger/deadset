import { ran } from "./ran.ts";
export class Clock01 { now(): number { return 1; } private tick(): void {} go(): void { this.tick(); } }
export interface Store01 { load(): string; save(s: string): void }
export class Notes01 { readonly #s: Store01; readonly #c: Clock01; constructor(s: Store01, c: Clock01) { this.#s = s; this.#c = c; } add(t: string): void { this.#s.save(`${this.#s.load()}${t}${this.#c.now()}`); } }
class Real01 implements Store01 { load(): string { return ran("Real01.load"); } save(s: string): void { ran("Real01.save"); void s; } }
export function run(): void { const c = new Clock01(); c.go(); new Notes01(new Real01(), c).add("a"); }
