// The path of a file beside this one is handed to a loader.
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
const here = dirname(fileURLToPath(import.meta.url));
export const jobs = [join(here, "jobs", "clean.ts"), `${here}/jobs/index.ts`];
export const unknown = join(here, "jobs", jobs.join());
