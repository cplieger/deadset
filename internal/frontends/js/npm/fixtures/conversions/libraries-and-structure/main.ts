import { seen } from "./ran.ts";
import { run as run0 } from "./c30.ts";
import { run as run1 } from "./c31.ts";
import { run as run2 } from "./c32.ts";
import { run as run3 } from "./c33.ts";
import { run as run4 } from "./c34.ts";
import { run as run5 } from "./c35.js";
import { run as run6 } from "./c36.ts";
import { run as run7 } from "./c37.ts";
import { run as run8 } from "./c38.ts";
import { run as run9 } from "./c39.ts";
import { run as run10 } from "./c40.ts";
import { run as run11 } from "./c41.ts";
import { run as run12 } from "./c42.ts";
import { run as run13 } from "./c43.ts";
import { run as run14 } from "./c44.ts";
import { run as run15 } from "./c45.ts";
import { run as run16 } from "./c46.ts";
import { run as run17 } from "./c47.ts";
import { run as run18 } from "./c48.ts";
import { run as run19 } from "./c49.ts";
import { run as run20 } from "./c50.ts";
import { run as run21 } from "./c51.ts";
import { run as run22 } from "./c52.ts";

for (const run of [run0, run1, run2, run3, run4, run5, run6, run7, run8, run9, run10, run11, run12, run13, run14, run15, run16, run17, run18, run19, run20, run21, run22]) {
  String(await run());
}
console.log(`RAN ${[...seen].join(",")}`);
