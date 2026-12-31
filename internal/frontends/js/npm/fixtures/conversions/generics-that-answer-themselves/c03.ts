import { ran } from "./ran.ts";
// ordinary: a generic method with a constraint, on a fluent class and a generic one
interface Go03 { go(): void }
class X03 { go(): void { ran("X03.go"); } }
class Y03 { go(): void { ran("Y03.go"); } }
class Chain03 { all: Go03[] = []; add<T extends Go03>(x: T): this { x.go(); return this; } }
class Bag03<K> { readonly k: K; constructor(k: K) { this.k = k; } put<T extends { go(): void }>(x: T): T { x.go(); return x; } }
export function run(): void { new Chain03().add(new X03()); new Bag03("a").put(new Y03()); }
