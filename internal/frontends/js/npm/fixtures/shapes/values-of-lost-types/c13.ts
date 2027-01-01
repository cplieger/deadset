import { ran } from "./ran.ts";
// context, as frameworks hand it on
interface Ctx13 { readonly state: Record<string, unknown> }
interface Session13 { userId(): string }
class CookieSession13 { userId(): string { return ran("CookieSession13.userId"); } }
type Mw13 = (c: Ctx13, next: () => void) => void;
const session13: Mw13 = (c, next) => { c.state["session"] = new CookieSession13(); next(); };
const show13: Mw13 = (c) => { (c.state["session"] as Session13).userId(); };
export function run(): void { const c: Ctx13 = { state: {} }; session13(c, () => { show13(c, () => {}); }); }
