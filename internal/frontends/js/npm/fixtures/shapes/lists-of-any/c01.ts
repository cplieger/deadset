import { ran } from "./ran.ts";
// lists of any filled straight on
class A01 { ping(): void { ran("A01.ping"); } }
class B01 { ping(): void { ran("B01.ping"); } }
class C01 { ping(): void { ran("C01.ping"); } }
class D01 { ping(): void { ran("D01.ping"); } }
const list01: any[] = []; const map01 = new Map<string, any>(); const set01 = new Set<any>(); const rec01: Record<string, any> = {};
export function run(): void { list01.push(new A01()); map01.set("b", new B01()); set01.add(new C01()); rec01["d"] = new D01(); list01[0].ping(); map01.get("b").ping(); for (const c of set01) { c.ping(); } rec01["d"].ping(); }
