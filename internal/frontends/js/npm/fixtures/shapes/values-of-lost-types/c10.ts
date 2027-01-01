import { ran } from "./ran.ts";
// an interface method taken out by name
interface Store10 { load(): string; save(s: string): void }
class Disk10 implements Store10 { load(): string { return ran("Disk10.load"); } save(s: string): void { ran("Disk10.save"); void s; } }
function hook10(s: Store10): [() => string, (x: string) => void] { const { load, save } = s; return [load, save]; }
export function run(): void { const [l, s] = hook10(new Disk10()); l(); s("a"); }
