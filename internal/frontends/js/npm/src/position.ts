import type { SourceFile } from "@typescript/native/ast";
import { relativePath } from "./paths.ts";
import { bytewise } from "./text/compare.ts";

/**
 * Where one declaration is written, as every report renders it.
 *
 * The column counts UTF-16 code units, which is the unit the SARIF specification
 * and the Language Server Protocol count in, and which is also the unit the
 * compiler's own positions are measured in, so no conversion stands between the
 * two.
 */
export interface Position {
  /** The declaring file's path below the target root, with the solidus as separator. */
  readonly path: string;
  /** The line the declaration starts on, counted from one. */
  readonly line: number;
  /** The column, counted from one in UTF-16 code units. */
  readonly column: number;
}

/** A position with the line its subject's last character is on. */
export interface SpanPosition extends Position {
  /** The line of the subject's last character. */
  readonly endLine: number;
}

/**
 * A file the program holds whose path is not below the target root, which leaves
 * the analysis unable to name a declaration it found. It ends the run rather than
 * being passed over, so a position that does not render is never silently dropped.
 */
class PositionError extends Error {
  /** The file as the program named it. */
  readonly file: string;

  constructor(file: string, root: string) {
    super(`${file} is not below ${root}`);
    this.name = "PositionError";
    this.file = file;
  }
}

/** Whether the compiler read one file through a content mapper, which makes it a component file. */
export function isComponentFile(file: SourceFile): boolean {
  return file.contentMapper !== undefined;
}

/**
 * The length of the file as it is written. A component file's module holds the file's
 * text at its own offsets and appends what it needs past its end.
 */
export function writtenLength(file: SourceFile): number {
  return isComponentFile(file) ? file.originalText.length : file.text.length;
}

/** Whether one character ends a line, under the language's line terminators. */
function endsLine(char: string | undefined): boolean {
  return char === "\n" || char === "\r" || char === "\u2028" || char === "\u2029";
}

/** The offset where the line holding `from` ends. */
export function lineEnd(text: string, from: number): number {
  let at = from;
  while (at < text.length && !endsLine(text[at])) {
    at += 1;
  }
  return at;
}

/**
 * The offset of the first token at or after `from`: whitespace, comments and a leading
 * hashbang are trivia.
 */
export function tokenStart(text: string, from: number): number {
  let at = from;
  if (at === 0 && text.startsWith("#!")) {
    at = lineEnd(text, 0);
  }
  for (;;) {
    if (/\s/u.test(text[at] ?? "")) {
      at += 1;
    } else if (text.startsWith("//", at)) {
      at = lineEnd(text, at);
    } else if (text.startsWith("/*", at)) {
      const close = text.indexOf("*/", at + 2);
      at = close < 0 ? text.length : close + 2;
    } else {
      return at;
    }
  }
}

/** The line, counted from one, of the first token at or after one offset of one file. */
export function startLine(file: SourceFile, offset: number): number {
  return file.getLineAndCharacterOfPosition(tokenStart(file.text, offset)).line + 1;
}

/** The offset in the file as written: one a component file's module appends goes through its span map. */
export function writtenOffset(file: SourceFile, offset: number): number {
  return isComponentFile(file) && offset >= file.originalText.length
    ? Math.min(
        file.spanMap?.virtualToOriginalPosition(offset).position ?? offset,
        file.originalText.length,
      )
    : offset;
}

/**
 * The position of one offset of one file, rendered against the target root.
 *
 * `offset` is a UTF-16 code unit offset into the file's text, which is what every
 * node of the tree carries. An offset a component file's module appends renders where
 * the module's span map places it in the file.
 */
export function renderPosition(file: SourceFile, root: string, offset: number): Position {
  const path = relativePath(root, file.fileName);
  if (path === undefined) {
    throw new PositionError(file.fileName, root);
  }
  const { line, character } = file.getLineAndCharacterOfPosition(writtenOffset(file, offset));
  return { path, line: line + 1, column: character + 1 };
}

/**
 * The identifier of the declaration written at one position: the path, the line and
 * the column joined by colons. It is what the graph keys on inside one run, and
 * what the configuration intersection compares across projects, because a handle is
 * meaningful only inside the program that produced it while a rendered position is
 * meaningful anywhere.
 */
export function positionKey(position: Position): string {
  return `${position.path}:${String(position.line)}:${String(position.column)}`;
}

/**
 * Two positions ordered by file, line and column, which is the order the inventory
 * reads in and the order every set of a run is reported in.
 */
export function byPosition(a: Position, b: Position): number {
  if (a.path !== b.path) {
    return bytewise(a.path, b.path);
  }
  if (a.line !== b.line) {
    return a.line - b.line;
  }
  return a.column - b.column;
}
