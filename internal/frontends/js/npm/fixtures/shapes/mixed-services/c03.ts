import { ran } from "./ran.ts";
class C03 { ping3(): void { ran("C03.ping3"); } }
const set03 = new Set<any>();
export function run(): void { set03.add(new C03()); for (const c of set03) { c.ping3(); } }
