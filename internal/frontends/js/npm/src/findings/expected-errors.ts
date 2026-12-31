/**
 * The lines an `@ts-expect-error` comment covers. The compiler fails on such a comment
 * once its line holds no error, so what the line declares is a check of the types.
 */

import type { SourceFile } from "@typescript/native/ast";
import { startLine } from "../position.ts";
import type { ProjectView } from "../session.ts";
import { sourceFilesOf } from "../source-files.ts";

/** The comment on a line of its own: a line comment, or the last line of a block comment. */
const EXPECTED = /^\s*(?:\/{2,3}\s*@ts-expect-error|[/*]*\s*@ts-expect-error.*\*\/)/u;

/** A line the compiler skips between the comment and the line it covers. */
const SKIPPED = /^\s*(?:\/\/|$)/u;

/** One line of one file, as the set of covered lines holds it. */
export function lineKey({ path, line }: { readonly path: string; readonly line: number }): string {
  return `${path}:${String(line)}`;
}

function coveredLines(file: SourceFile): readonly number[] {
  if (!file.text.includes("@ts-expect-error")) {
    return [];
  }
  const found: number[] = [];
  let expected = false;
  let offset = 0;
  for (const line of file.text.split("\n")) {
    if (EXPECTED.test(line)) {
      expected = true;
    } else if (expected && !SKIPPED.test(line)) {
      found.push(startLine(file, offset));
      expected = false;
    }
    offset += line.length + 1;
  }
  return found;
}

/** The key of each line of a project's own files that such a comment covers. */
export function expectedErrorLines<Brand>(
  project: ProjectView<Brand>,
  targetRoot: string,
): readonly string[] {
  return [...sourceFilesOf(project, targetRoot).byPath].flatMap(([path, file]) =>
    coveredLines(file).map((line) => lineKey({ path, line })),
  );
}
