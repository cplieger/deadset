import { ran } from "./ran.ts";
// what a queue of unknown hands back to a check by instanceof of a base
class G07 { ping7(): void { ran("G07.ping7"); } }
const list07: any[] = [];
export function run(): void { list07.unshift(new G07()); list07.at(0).ping7(); }
