import { ran } from "./ran.ts";
// inherited template method with a property typed by an interface
interface P02 { readonly n: number }
class M02 { readonly n = 1; toString() { return ran("M02"); } }
class Page02 { title(): P02 { return { n: 0 }; } render(): string { return `<h1>${this.title()}</h1>`; } }
class Home02 extends Page02 { override title() { return new M02(); } }
export function run(): string { return new Home02().render(); }
