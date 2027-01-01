import { ran } from "./ran.ts";
// an abstract class as a token
abstract class Clock11 { abstract now(): number; }
class Fixed11 { now(): number { ran("Fixed11.now"); return 1; } }
class Box11 { readonly #m = new Map<unknown, () => unknown>(); bind<T>(token: abstract new () => T, impl: new () => T): this { this.#m.set(token, () => new impl()); return this; } get<T>(token: abstract new () => T): T { return this.#m.get(token)?.() as T; } }
export function run(): void { new Box11().bind(Clock11, Fixed11).get(Clock11).now(); }
