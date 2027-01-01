import { ran } from "./ran.ts";
// unnamed classes: a default with a base, one made in place, one with a text
import Job01 from "./job01.ts";
import Tag01 from "./tag01.ts";
interface Work01 { work(): void }
export function run(): string { const all: Work01[] = [new Job01(), new (class { work(): void { ran("inline.work"); } })()]; for (const w of all) { w.work(); } return `${new Tag01()}`; }
