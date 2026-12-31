// No configuration lists this script, which a loader runs as it is written.
import { Counter } from "../src/counter.ts";
const counter = new Counter();
counter.reset();
function unused(): void {}
start(join(import.meta.dirname, "../src/job.ts"));
declare function start(path: string): void;
declare function join(...parts: string[]): string;
