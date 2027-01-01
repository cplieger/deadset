import { ran } from "./ran.ts";
// a label map keyed by an object's text, a cache key of parts
class Key03 { readonly a = 1; toString(): string { return ran("Key03.toString"); } }
class Part03 { readonly a = 1; toString(): string { return ran("Part03.toString"); } }
const cache03: Record<string, number> = {};
const key03 = (...parts: readonly unknown[]): string => parts.join(":");
export function run(): void { cache03[`${new Key03()}`] = 1; cache03[key03("a", new Part03())] = 2; }
