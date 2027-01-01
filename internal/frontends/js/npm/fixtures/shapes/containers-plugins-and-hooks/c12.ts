import { ran } from "./ran.ts";
// a downcast of a value that was an interface before
interface Item12 { readonly id: string }
class Folder12 { readonly id = "f"; open(): void { ran("Folder12.open"); } }
const items12: Item12[] = [new Folder12()];
export function run(): void { for (const i of items12) { (i as Item12 & { open(): void }).open(); } }
