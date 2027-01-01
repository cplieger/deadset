import { ran } from "./ran.ts";
// a guard by a kind
interface Item05 { readonly kind: string }
interface Openable05 extends Item05 { open(): void }
const isOpenable05 = (i: Item05): i is Openable05 => i.kind === "folder";
class Folder05 { readonly kind = "folder"; open(): void { ran("Folder05.open"); } }
const items05: Item05[] = [new Folder05()];
export function run(): void { for (const i of items05) { if (isOpenable05(i)) { i.open(); } } items05.filter(isOpenable05).forEach((i) => { i.open(); }); }
