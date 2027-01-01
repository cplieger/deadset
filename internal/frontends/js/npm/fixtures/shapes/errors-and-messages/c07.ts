import { ran } from "./ran.ts";
// a heap with its order given as an object, a sorter as a class
interface Order07<T> { compare(a: T, b: T): number }
class ByLen07 { compare(a: string, b: string): number { ran("ByLen07.compare"); return a.length - b.length; } }
function sort07<T>(xs: T[], o: Order07<NoInfer<T>>): T[] { return xs.sort((a, b) => o.compare(a, b)); }
export function run(): void { sort07(["aa", "b"], new ByLen07()); }
