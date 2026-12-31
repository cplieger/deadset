import { seen } from "./ran.ts";
import { run as run0 } from "./c01.ts";
import { run as run1 } from "./c02.ts";
import { run as run2 } from "./c03.ts";
import { run as run3 } from "./c04.ts";
import { run as run4 } from "./c05.ts";
import { run as run5 } from "./c06.ts";
import { run as run6 } from "./c07.ts";
import { run as run7 } from "./c08.ts";
import { run as run8 } from "./c09.ts";
import { run as run9 } from "./c10.ts";
import { run as run10 } from "./c11.ts";
import { run as run11 } from "./c12.ts";
import { run as run12 } from "./c13.ts";
import { run as run13 } from "./c14.ts";
import { run as run14 } from "./c15.ts";
import { run as run15 } from "./c16.ts";
import { run as run16 } from "./c17.ts";
import { run as run17 } from "./c18.ts";
import { run as run18 } from "./c19.ts";
import { run as run19 } from "./c20.ts";
import { run as run20 } from "./c21.ts";
import { run as run21 } from "./c22.ts";

for (const run of [run0, run1, run2, run3, run4, run5, run6, run7, run8, run9, run10, run11, run12, run13, run14, run15, run16, run17, run18, run19, run20, run21]) {
  String(await run());
}
console.log(`RAN ${[...seen].join(",")}`);
