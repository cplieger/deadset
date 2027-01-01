import { ran } from "./ran.ts";
// methods named by a symbol of the program
const init13 = Symbol("init");
interface Boot13 { [init13](): void }
class Db13 { [init13](): void { ran("Db13.[init13]"); } }
function boot13(all: readonly Boot13[]): void { for (const b of all) { b[init13](); } }
export function run(): void { boot13([new Db13()]); }
