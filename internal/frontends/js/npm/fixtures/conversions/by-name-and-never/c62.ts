import { ran } from "./ran.ts";
// how an ordinary method is judged when met structurally
class M62 { readonly n = 1; render() { return ran("M62"); } }
class N62 { readonly n = 1; toString() { return ran("N62"); } }
interface S62 { toString(): string }
function label62(x: { render(): string }): string { return x.render(); }
function text62(x: S62): string { return x.toString(); }
export function run(): string { return label62(new M62()) + text62(new N62()); }
