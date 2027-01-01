import { ran } from "./ran.ts";
// states kept by name in an object
class State11 { enter() { ran("State11.enter"); } leave() { ran("State11.leave"); } }
const states11 = {};
function add11(name, s) { states11[name] = s; }
function go11(name) { states11[name].enter(); const s = Object.values(states11)[0]; s.leave(); }
export function run() { add11("a", new State11()); go11("a"); }
