import { ran } from "./ran.ts";
// DI container by class token
class M12 { readonly n = 1; toString() { return ran("M12"); } }
class C12 { readonly #m = new Map<unknown, unknown>(); get<T>(token: new () => T): T { let v = this.#m.get(token); if (v === undefined) { v = new token(); this.#m.set(token, v); } return v as T; } }
export function run(): string { return `${new C12().get(M12)}`; }
