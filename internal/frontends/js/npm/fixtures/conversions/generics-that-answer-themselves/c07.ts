import { ran } from "./ran.ts";
// a typed pipeline of a class with two parameters
class M07 { readonly n = 1; toJSON() { return ran("M07.toJSON"); } }
class Pipe07<I, O> { readonly #f: (i: I) => O; constructor(f: (i: I) => O) { this.#f = f; } to<N>(g: (o: O) => N): Pipe07<I, N> { return new Pipe07((i: I) => g(this.#f(i))); } send(i: I): string { return JSON.stringify(this.#f(i)); } }
export function run(): void { new Pipe07((n: number) => n).to((n) => ({ n, at: new M07() })).send(1); }
