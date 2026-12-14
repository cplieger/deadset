/**
 * The lines the worker writes on its error stream beside a graph, which the host relays as
 * this front end's: where the run read its target only in part, so a reader sees why a
 * declaration there is held or a configuration is missing.
 */

import type { RunAnalysis } from "./analysis.ts";
import type { UnreadInput } from "./load/plan.ts";
import { partialNotes } from "./partial.ts";
import { relativePath } from "./paths.ts";

/**
 * Every diagnostic line of `run`, each without a prefix: the configurations dropped and the
 * questions left unanswered, the configurations whose component files or libraries were not
 * read, the inputs that could not be read, and the component start tags no block was read
 * for. `targetRoot` is absolute, and every path is named below it.
 */
export function diagnostics(run: RunAnalysis["run"], targetRoot: string): readonly string[] {
  const below = (path: string): string => relativePath(targetRoot, path) ?? path;
  return [
    ...partialNotes({ notBuilt: run.notBuilt, unanswered: run.unanswered, targetRoot }),
    ...run.componentsUnread.map(
      ({ configFile, reason }) =>
        `${below(configFile)}: its component files are not read: ${reason}`,
    ),
    ...run.librariesUnfound.map(
      ({ configFile, error }) =>
        `${below(configFile)}: ${error}: the configuration is analyzed without that library`,
    ),
    ...run.unread.map((one) => unreadLine(one, below)),
    ...run.componentWarnings.map(
      (warning) =>
        `${warning.path}:${String(warning.line)}: a <script> start tag that begins a line is not read as a block: ${warning.reason}`,
    ),
  ];
}

/** The line one input the run could not read is named by. */
function unreadLine(input: UnreadInput, below: (path: string) => string): string {
  switch (input.kind) {
    case "manifest":
      return input.reason === undefined
        ? `${below(input.manifest)} does not parse, so the manifest facts of the program formed for its package are unanswered: correct the manifest`
        : `${below(input.manifest)} cannot be read, so the manifest facts of the program formed for its package are unanswered: give the run read access to it: ${input.reason}`;
    case "ignore-file":
      return `${below(input.path)} cannot be read, so the JavaScript files it would ignore are analyzed: ${input.reason}`;
  }
}
