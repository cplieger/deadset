import { ran } from "./ran.ts";
// constraint of a type parameter, member of it
interface P02 { readonly n: number }
class M02 { readonly n = 1; toString() { return ran("M02"); } }
interface Shape02 { label(): P02 }
class Foo02 { label() { return new M02(); } }
function show02<T extends Shape02>(s: T): string { return `${s.label()}`; }
export function run(): string { return show02(new Foo02()); }
