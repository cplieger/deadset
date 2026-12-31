import { ran } from "./ran.ts";
// null-prototype: an overloaded method of a class
class M04 { readonly n = 1; toString() { return ran("M04"); } }
class Log04 { readonly out: string[] = []; write(x: string): void; write(x: M04): void; write(x: unknown): void { this.out.push(String(x)); } }
export function run(): string { const l = new Log04(); l.write(new M04()); l.write("a"); return l.out.join(); }
