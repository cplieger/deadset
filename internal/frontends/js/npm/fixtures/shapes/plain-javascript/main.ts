import { seen } from "./ran.ts";
import { run as run0 } from "./c01.js";
import { run as run1 } from "./c02.js";
import { run as run2 } from "./c03.js";
import { run as run3 } from "./c04.js";
import { run as run4 } from "./c05.js";
import { run as run5 } from "./c06.js";
import { run as run6 } from "./c07.js";
import { run as run7 } from "./c08.js";
import { run as run8 } from "./c09.js";
import { run as run9 } from "./c10.js";
import { run as run10 } from "./c11.js";

for (const run of [run0, run1, run2, run3, run4, run5, run6, run7, run8, run9, run10]) {
  await run();
}
console.log(`RAN ${[...seen].join(",")}`);
