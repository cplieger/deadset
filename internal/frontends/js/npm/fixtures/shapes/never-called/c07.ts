import { ran } from "./ran.ts";
// a static helper of a class handed over as a value
interface Ctor07 { new (): Item07; readonly label: string }
class Item07 { readonly n = 1; }
class Special07 extends Item07 { static readonly label = "s"; static parse(): void { ran("Special07.parse"); } }
export function run(): number { const all: Ctor07[] = [Special07]; return all.map((C) => new C().n + C.label.length).length; }
