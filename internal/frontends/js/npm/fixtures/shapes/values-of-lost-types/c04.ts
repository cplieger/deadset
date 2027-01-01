import { ran } from "./ran.ts";
// the same over an interface, with entries
interface Services04 { readonly mail: Mail04 }
class Mail04 { open(): void { ran("Mail04.open"); } }
function openAll04(s: Services04): void { for (const [, one] of Object.entries(s)) { one.open(); } }
export function run(): void { openAll04({ mail: new Mail04() }); }
