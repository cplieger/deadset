/**
 * The files that a line of some text of the target runs: a shell script, a task runner's file, a
 * container's, or a page that tells a person what to type. No reader of these takes their
 * commands apart, so such a line says that a file may be run, not that it is.
 */

import { filesBelow } from "../fs/tree.ts";
import type { Host } from "../host.ts";
import { ancestors, dirnamePath, joinPath, relativePath, resolvePath } from "../paths.ts";

/** A text that holds commands, by its ending or its whole name. */
const TEXT =
  /\.(?:sh|bash|zsh|fish|ps1|cmd|bat|toml|ya?ml|just|mdx?|txt)$|^(?:docker|just|proc|task|earth)file$/iu;

/** The largest text read, in characters: a longer one is data. */
const TEXT_LIMIT = 200_000;

/** A line a `#` opens, a comment where it is no heading. */
const COMMENT = /^[ \t]*#.*$/gmu;

/** A line that runs JavaScript, from the word that does to its end, a comment or that of its code span. */
const RUN = /\b(?:node|nodejs|tsx|ts-node|vite-node|jiti|bunx?|deno|npx|pnpm|yarn)\s[^\n`#]*/gu;

/** A path of a source file such a line writes. */
const SOURCE_PATH =
  /(?<![\w@$}*./-])(?:\.{1,2}\/)*[\w@-][\w@.-]*(?:\/[\w@.-]+)*\.[cm]?[jt]sx?(?![\w/.-])/gu;

/**
 * The paths below `root` of the files in `held` that a text of the target runs: each path a
 * line writes, read against the directory of its text and every one above it, since a script
 * is started from any of them, with the source of a `.js` it names.
 */
export function writtenRuns(
  host: Host,
  targetRoot: string,
  held: ReadonlySet<string>,
): ReadonlySet<string> {
  const root = resolvePath(host.workingDirectory(), targetRoot);
  const found = new Set<string>();
  for (const below of filesBelow(host, root, (name) => TEXT.test(name))) {
    const path = joinPath(root, below);
    const written = [...textOf(host, path).replace(COMMENT, "").matchAll(RUN)].flatMap(([line]) =>
      [...line.matchAll(SOURCE_PATH)].map(([one]) => one),
    );
    for (const dir of written.length === 0 ? [] : ancestors(dirnamePath(path), root)) {
      for (const one of written) {
        const named = relativePath(root, resolvePath(dir, one)) ?? "";
        [named, named.replace(/js(x?)$/u, "ts$1")]
          .filter((source) => held.has(source))
          .forEach((source) => found.add(source));
      }
    }
  }
  return found;
}

/** The text of one file, or none where it cannot be read or is data. */
function textOf(host: Host, path: string): string {
  try {
    const text = host.readFile(path);
    return text.length > TEXT_LIMIT ? "" : text;
  } catch {
    return "";
  }
}
