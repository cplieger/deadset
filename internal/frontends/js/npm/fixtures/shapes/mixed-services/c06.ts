import { ran } from "./ran.ts";
class F06 { ping6(): void { ran("F06.ping6"); } }
export function run(): void { const list06: any[] = []; const f = new F06(); list06.push(f); list06.forEach((x) => { x.ping6(); }); }
