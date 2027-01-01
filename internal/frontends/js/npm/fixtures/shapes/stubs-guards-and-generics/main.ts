import { ran } from "./ran.ts";
import { run as c01 } from "./c01.ts";
import { run as c02 } from "./c02.ts";
import { run as c03 } from "./c03.ts";
import { run as c04 } from "./c04.ts";
import { run as c05 } from "./c05.ts";
import { run as c06 } from "./c06.ts";
import { run as c07 } from "./c07.ts";
for (const run of [c01, c02, c03, c04, c05, c06, c07]) { run(); }
ran("main");
