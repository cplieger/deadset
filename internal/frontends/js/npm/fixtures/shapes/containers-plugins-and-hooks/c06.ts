import { ran } from "./ran.ts";
// class expressions and an unnamed default class
import Plugin06 from "./plugin06.ts";
interface Step06 { exec(): void }
const Compile06 = class { exec(): void { ran("Compile06.exec"); } };
function go06(steps: readonly Step06[]): void { for (const s of steps) { s.exec(); } }
export function run(): void { go06([new Compile06(), new Plugin06()]); }
