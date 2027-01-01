import { ran } from "./ran.ts";
class B02 { ping2(): void { ran("B02.ping2"); } }
const map02 = new Map<string, any>();
export function run(): void { map02.set("b", new B02()); map02.get("b").ping2(); }
