import { ran } from "./ran.ts";
class E05 { ping5(): void { ran("E05.ping5"); } }
const list05: any[] = [new E05()];
export function run(): void { list05[0].ping5(); }
