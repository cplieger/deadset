import { ran } from "./ran.ts";
// values kept in lists of any and unknown
class Hub02 { readonly #all: any[] = []; readonly #set = new Set<any>(); use(p: any): void { this.#all.push(p); } watch(p: any): void { this.#set.add(p); } go(): void { for (const p of this.#all) { p.boot(); } for (const p of this.#set) { p.peek(); } } }
class Cache02 { boot(): void { ran("Cache02.boot"); } }
class View02 { peek(): void { ran("View02.peek"); } }
export function run(): void { const h = new Hub02(); h.use(new Cache02()); h.watch(new View02()); h.go(); }
