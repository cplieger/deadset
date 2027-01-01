import { ran } from "./ran.ts";
// one class of a base kept in a list and called by its own shape
interface Named05 { readonly name: string }
class Cat05 { readonly name = "c"; purr5(): void { ran("Cat05.purr5"); } }
const by05 = <K extends string>(x: Named05, k: K): x is Named05 & Record<K, () => void> => typeof (x as unknown as Record<string, unknown>)[k] === "function";
export function run(): void { const all: Named05[] = [new Cat05()]; for (const a of all) { if (by05(a, "purr5")) { a.purr5(); } } }
