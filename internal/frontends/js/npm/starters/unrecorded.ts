/**
 * Prints a vitest name pattern, one per line, for each starter row whose record was made
 * at other pins than this directory's `package.json`: the rows scripts/record-starters.sh
 * records again.
 */

import { isRecorded, STARTERS, testName } from "./starters.ts";

const escape = (text: string): string => text.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");

for (const starter of STARTERS) {
  if (!isRecorded(starter)) {
    process.stdout.write(`${escape(testName(starter, "record"))}\n`);
  }
}
