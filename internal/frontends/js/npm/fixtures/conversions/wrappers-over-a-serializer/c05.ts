import { ran } from "./ran.ts";
// a union of a type and its extension, narrowed
interface P05 { readonly kind: string }
class M05 { readonly kind = "m"; toString() { return ran("M05"); } }
class N05 { readonly kind = "n"; toString() { return ran("N05"); } }
const all05: P05[] = [new M05(), new N05()];
export function run(): string { return all05.filter((x) => x.kind === "m").map((x) => `<${x}>`).join() + all05.join(); }
