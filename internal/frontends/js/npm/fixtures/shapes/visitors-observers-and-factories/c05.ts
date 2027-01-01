import { ran } from "./ran.ts";
// a map made from entries, a tuple list, a part of Console
type Handler05 = { handle(s: string): void };
class Ping05 { handle(s: string): void { ran("Ping05.handle"); void s; } }
class Quit05 { handle(s: string): void { ran("Quit05.handle"); void s; } }
class Quiet05 { info(...a: unknown[]): void { ran("Quiet05.info"); void a; } }
function route05(m: ReadonlyMap<string, Handler05>, log: Pick<Console, "info"> = console): void { m.forEach((h, k) => { log.info(k); h.handle(k); }); }
export function run(): void { route05(new Map(Object.entries({ ping: new Ping05() })), new Quiet05()); const t: [string, Handler05][] = [["quit", new Quit05()]]; route05(new Map(t), new Quiet05()); }
