import { ran } from "./ran.ts";
// passed to a base class's list only
class Shape06 { readonly k: number = 1; }
class Dot06 extends Shape06 { draw(): void { ran("Dot06.draw"); } }
interface Drawable06 { draw(): void }
class Brush06 { draw(): void { ran("Brush06.draw"); } }
function paint06(d: Drawable06): void { d.draw(); }
export function run(): number { paint06(new Brush06()); const all: Shape06[] = [new Dot06()]; return all.length; }
