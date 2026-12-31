import { ran } from "./ran.ts";
// map of an option type, the result shown inside another generic class
class M05 { readonly n = 1; toString() { return ran("M05.toString"); } }
class Lazy05<T> { readonly #f: () => T; constructor(f: () => T) { this.#f = f; } map<U>(g: (t: T) => U): Lazy05<U> { return new Lazy05<U>(() => g(this.#f())); } text(): string { return `${this.#f()}`; } }
export function run(): void { new Lazy05(() => 1).map(() => new M05()).text(); }
