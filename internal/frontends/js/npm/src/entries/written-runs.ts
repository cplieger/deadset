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

/** A command that runs JavaScript, from the word that does to its end or that of its code span. */
const RUN =
  /\b(?:node|nodejs|tsx|ts-node|vite-node|jiti|bunx?|deno|npx|pnpm|yarn)[ \t][^\n`#&|;]*/gu;

/** A word that is the path of a source file. */
const SOURCE_PATH = /^[\w@.-][\w@./-]*\.[cm]?[jt]sx?$/u;

/** The source files one command starts or loads: each value of an option, up to the first other. */
function startedBy(command: string): readonly string[] {
  const words = command.split(/[\s"'=]+/u);
  const paths = words.flatMap((word, at) =>
    SOURCE_PATH.test(word) ? [{ word, option: words[at - 1]?.startsWith("-") === true }] : [],
  );
  const first = paths.findIndex((one) => !one.option);
  return (first < 0 ? paths : paths.slice(0, first + 1)).map((one) => one.word);
}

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
    const written = [...textOf(host, path).replace(COMMENT, "").matchAll(RUN)].flatMap(
      ([command]) => startedBy(command),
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
