import { ran } from "./ran.ts";
// protocols of texts and of instanceof
class Even07 { static [Symbol.hasInstance](n: unknown): boolean { ran("Even07.[Symbol.hasInstance]"); return n === 2; } }
class Mask07 { [Symbol.replace](s: string, r: string): string { ran("Mask07.[Symbol.replace]"); return s + r; } [Symbol.split](s: string): string[] { ran("Mask07.[Symbol.split]"); return [s]; } }
export function run(): void { void ((2 as unknown) instanceof Even07); "a".replace(new Mask07(), "b"); "a".split(new Mask07()); }
