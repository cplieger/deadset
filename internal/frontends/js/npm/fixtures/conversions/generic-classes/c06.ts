import { ran } from "./ran.ts";
// a generic container whose fill is inherited
class M06 { readonly n = 1; toString() { return ran("M06"); } }
abstract class Repo06<T> { protected readonly rows: T[] = []; add(r: T): void { this.rows.push(r); } csv(): string { return this.rows.map((r) => `${r}`).join("\n"); } }
class Money06 extends Repo06<M06> {}
export function run(): string { const r = new Money06(); r.add(new M06()); return r.csv(); }
