import { ran } from "./ran.ts";
// a class whose value is logged and mapped, one method unused
class User03 { readonly name = "u"; rename(): void { ran("User03.rename"); } }
export function run(): void { const m = new Map([["a", new User03()]]); console.log([...m.values()].map((u) => u.name).join().length > 9); }
