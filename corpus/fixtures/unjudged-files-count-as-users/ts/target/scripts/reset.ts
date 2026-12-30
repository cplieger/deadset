// No configuration lists this script, which a loader runs as it is written.
import { Counter } from "../src/counter.ts";
const counter = new Counter();
counter.reset();
function unused(): void {}
