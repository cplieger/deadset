import { ran } from "./ran.ts";
// a WeakMap of private parts and a Map of handlers
const parts08 = new WeakMap();
class Engine08 { rev() { ran("Engine08.rev"); } }
class Car08 { constructor() { parts08.set(this, { engine: new Engine08() }); } go() { ran("Car08.go"); parts08.get(this).engine.rev(); } }
export function run() { new Car08().go(); }
