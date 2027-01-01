import { ran } from "./ran.ts";
// Object.entries and Object.values over an interface, with a name of no global
interface Services01 { readonly mail: Mail01 }
class Mail01 { deliver(): void { ran("Mail01.deliver"); } }
function all01(s: Services01): void { for (const [, one] of Object.entries(s)) { one.deliver(); } }
export function run(): void { all01({ mail: new Mail01() }); }
