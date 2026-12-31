import { ran } from "./ran.ts";
// tuple swap by destructuring assignment, arguments through bind and apply
interface P10 { readonly n: number }
class M10 { readonly n = 1; toString() { return ran("M10"); } }
class N10 { readonly n = 1; toString() { return ran("N10"); } }
function show10(a: P10, b: P10): string { return `${a}${b}`; }
export function run(): string { return show10.apply(null, [new M10(), new N10()]) + show10.bind(null, new M10())(new N10()); }
