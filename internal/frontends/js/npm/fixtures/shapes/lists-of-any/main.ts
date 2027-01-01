import { seen } from "./ran.ts";
import { run as run0 } from "./c01.ts";
import { run as run1 } from "./c02.ts";

for (const run of [run0, run1]) {
  await run();
}
console.log(`RAN ${[...seen].join(",")}`);
