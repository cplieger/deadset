import { ran } from "./ran.ts";
// a container by hand: values kept as unknown, asked back as an interface
interface Logger01 { info(m: string): void }
class Container01 { readonly #m = new Map<string, unknown>(); set(k: string, v: unknown): void { this.#m.set(k, v); } get<T>(k: string): T { return this.#m.get(k) as T; } }
class ConsoleLogger01 { info(m: string): void { ran("ConsoleLogger01.info"); void m; } flush(): void { ran("ConsoleLogger01.flush"); } }
export function run(): void { const c = new Container01(); c.set("log", new ConsoleLogger01()); c.get<Logger01>("log").info("x"); }
