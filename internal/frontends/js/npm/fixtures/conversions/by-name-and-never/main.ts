import { seen } from "./ran.ts";
import { run as run0 } from "./c60.ts";
import { run as run1 } from "./c61.ts";
import { run as run2 } from "./c62.ts";
import { run as run3 } from "./c63.ts";
import { run as run4 } from "./c64.ts";
import { run as run5 } from "./c65.ts";
import { run as run6 } from "./c66.ts";
import { run as run7 } from "./c67.ts";
import { run as run8 } from "./c68.ts";
import { run as run9 } from "./c69.ts";
import { run as run10 } from "./c70.ts";
import { run as run11 } from "./c71.ts";
import { run as run12 } from "./c72.ts";
import { run as run13 } from "./c73.ts";
import { run as run14 } from "./c74.ts";
import { run as run15 } from "./c75.ts";
import { run as run16 } from "./c76.ts";
import { run as run17 } from "./c77.ts";
import { run as run18 } from "./c78.ts";
import { run as run19 } from "./c79.ts";
import { run as run20 } from "./c80.ts";

for (const run of [run0, run1, run2, run3, run4, run5, run6, run7, run8, run9, run10, run11, run12, run13, run14, run15, run16, run17, run18, run19, run20]) {
  String(await run());
}
console.log(`RAN ${[...seen].join(",")}`);
