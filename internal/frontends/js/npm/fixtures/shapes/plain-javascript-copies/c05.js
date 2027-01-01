import { ran } from "./ran.ts";
// constructor functions and prototypes, with a class that takes them over
function Timer05() { this.t = 0; }
Timer05.prototype.start = function start() { ran("Timer05.start"); };
class Slow05 extends Timer05 { tick() { ran("Slow05.tick"); this.start(); } }
export function run() { new Slow05().tick(); }
