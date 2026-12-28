/**
 * The Contract's bound on a document the run is handed: the repository configuration and
 * the scope document.
 */

import { CONFIG_MAX_BYTES } from "../contract/config.generated.ts";
import { utf8Length } from "../text/utf8.ts";
import { UsageError } from "../usage.ts";

/** Refuses a document past the Contract's bound with the usage code, naming it `label`. */
export function refuseOverBound(label: string, text: string): void {
  if (utf8Length(text) > CONFIG_MAX_BYTES) {
    throw new UsageError(`${label}: holds more than ${String(CONFIG_MAX_BYTES)} bytes`);
  }
}
