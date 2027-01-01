import { ran } from "./ran.ts";
// inspect's own method name and a class that answers a union
class Secret07 { readonly n = 1; [Symbol.for("nodejs.util.inspect.custom")](): string { return ran("Secret07.inspect"); } }
export function run(): void { console.log(new Secret07()); }
