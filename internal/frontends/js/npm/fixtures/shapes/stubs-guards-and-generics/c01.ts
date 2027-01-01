import { ran } from "./ran.ts";
// a stub with one of two methods comes back from a value of no type
interface Client01 { run(): void; stop(): void }
class Fake01 { run(): void { ran("Fake01.run"); } spare(): void { ran("Fake01.spare"); } }
export function run(): void { const box: unknown = new Fake01(); (box as Client01).run(); }
