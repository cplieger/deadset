import { ran } from "./ran.ts";
// yield*, spread, destructuring and Array.from of a class
class Deck08 { *[Symbol.iterator](): Generator<number> { ran("Deck08.[Symbol.iterator]"); yield 1; } }
class Pile08 { *[Symbol.iterator](): Generator<number> { ran("Pile08.[Symbol.iterator]"); yield 1; } }
class Hand08 { *[Symbol.iterator](): Generator<number> { ran("Hand08.[Symbol.iterator]"); yield 1; } }
function* both08() { yield* new Deck08(); }
export function run(): void { [...both08()]; const [a] = new Pile08(); void a; Math.max(...new Hand08()); }
