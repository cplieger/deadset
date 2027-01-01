import { ran } from "./ran.ts";
// a lazily joined class of lines; a class extending another by a function's answer
class Line06 { readonly s = "a"; toString(): string { return ran("Line06.toString"); } }
class Code06 { readonly #l: (string | Line06 | Code06)[] = []; add(...l: (string | Line06 | Code06)[]): Code06 { this.#l.push(...l); return this; } toString(): string { ran("Code06.toString"); return this.#l.map((x) => `${x}`).join("\n"); } }
export function run(): number { return new Code06().add("a", new Line06(), new Code06().add(new Line06())).toString().length; }
