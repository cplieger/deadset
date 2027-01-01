import { ran } from "./ran.ts";
class A01 { ping1(): void { ran("A01.ping1"); } }
const list01: any[] = [];
export function run(): void { list01.push(new A01()); list01[0].ping1(); }
