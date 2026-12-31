import { ran } from "./ran.ts";
// field initializer in an unread field
class M05 { readonly n = 1; toString() { return ran("M05"); } }
class Order05 { readonly label = `${new M05()}`; }
export function run(): string { return JSON.stringify(new Order05()); }
