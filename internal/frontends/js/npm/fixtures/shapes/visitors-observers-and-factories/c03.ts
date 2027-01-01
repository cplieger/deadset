import { ran } from "./ran.ts";
// a repository of T and a service over it
interface Repo03<T> { byId(id: string): Promise<T | undefined>; put(x: T): Promise<void> }
interface User03 { readonly id: string }
class Memory03<T extends { readonly id: string }> { readonly #m = new Map<string, T>(); async byId(id: string): Promise<T | undefined> { ran("Memory03.byId"); return this.#m.get(id); } async put(x: T): Promise<void> { ran("Memory03.put"); this.#m.set(x.id, x); } }
class Users03 { readonly #r: Repo03<User03>; constructor(deps: { users: Repo03<User03> }) { this.#r = deps.users; } async add(id: string): Promise<User03 | undefined> { await this.#r.put({ id }); return await this.#r.byId(id); } }
export async function run(): Promise<void> { const deps = { users: new Memory03<User03>() }; await new Users03(deps).add("a"); }
