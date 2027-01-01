import { ran } from "./ran.ts";
// the text of a value read from a typed store by a key of its own
class Lang10 { readonly c = "en"; toString(): string { return ran("Lang10.toString"); } }
interface Settings10 { readonly lang: { readonly c: string }; readonly dark: boolean }
class Store10<S extends object> { #s: S; readonly #subs: ((s: S) => void)[] = []; constructor(s: S) { this.#s = s; } get<K extends keyof S>(k: K): S[K] { return this.#s[k]; } set(p: Partial<S>): void { this.#s = { ...this.#s, ...p }; for (const f of this.#subs) { f(this.#s); } } on(f: (s: S) => void): void { this.#subs.push(f); } }
export function run(): string { const s = new Store10<Settings10>({ lang: { c: "de" }, dark: false }); let t = ""; s.on((x) => { t += `${x.lang}`; }); s.set({ lang: new Lang10() }); return t + `${s.get("lang")}`; }
