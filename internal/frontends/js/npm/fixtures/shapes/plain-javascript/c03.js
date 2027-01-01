import { ran } from "./ran.ts";
// a method taken out of an untyped value
class Bus03 { emit(x) { ran("Bus03.emit"); return x; } on(x) { ran("Bus03.on"); return x; } }
function wire03(bus) { const { emit, on: listen } = bus; emit.call(bus, 1); listen.call(bus, 2); }
export function run() { wire03(new Bus03()); }
