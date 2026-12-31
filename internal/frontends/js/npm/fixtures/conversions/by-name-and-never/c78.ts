import { ran } from "./ran.ts";
// a builder that answers this
class M78 { readonly n = 1; toString() { return ran("M78"); } }
class B78 { readonly parts: unknown[] = []; add(...xs: unknown[]): this { this.parts.push(...xs); return this; } text(): string { return this.parts.map((x) => `${x}`).join(""); } }
export function run(): string { return new B78().add(new M78()).text(); }
