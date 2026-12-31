import { ran } from "./ran.ts";
// unread static field, module side effect
class M60 { readonly n = 1; toString() { return ran("M60"); } }
class N60 { readonly n = 1; toString() { return ran("N60"); } }
class S60 { static readonly banner = `${new M60()}`; go() { return "x"; } }
class T60 { static last = ""; static { T60.last = `${new N60()}`; } go() { return T60.last; } }
export function run(): string { return new S60().go() + new T60().go(); }
