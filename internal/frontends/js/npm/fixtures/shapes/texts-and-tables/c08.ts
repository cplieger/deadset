import { ran } from "./ran.ts";
// an override of the text a base's text is made of
abstract class Shape08 { abstract title(): string; toString(): string { ran("Shape08.toString"); return this.title(); } }
class Box08 extends Shape08 { title(): string { return ran("Box08.title"); } }
class Tall08 extends Box08 { override toString(): string { ran("Tall08.toString"); return super.toString(); } }
export function run(): string { const all: readonly Shape08[] = [new Box08(), new Tall08()]; return all.join(); }
