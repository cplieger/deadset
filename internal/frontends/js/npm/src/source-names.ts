/**
 * The source an output is built from as far as names tell, for a build no compiler
 * configuration describes: a bundler need not name its input, and a tree is often read
 * before its first build.
 */

import { relativePath } from "./paths.ts";
import { matchesSubpath, SUBPATH_WILDCARD } from "./source-files.ts";

/** The directory a package keeps its sources in where several could hold them, by convention. */
const SOURCE_DIRECTORY = "src";

/** A file name the compiler reads as a declaration file, which no output is built from. */
const DECLARATION_FILE = /\.d\.(?:[^./]+\.)?[mc]?ts$/u;

/** A file name no build writes: a TypeScript source's, which is no output to find a source of. */
const SOURCE_ONLY = /(?<!\.d)\.[cm]?tsx?$/u;

/** The extension the name of a source or of its output drops. */
export const SOURCE_EXTENSION = /\.(?:d\.)?[cm]?[jt]sx?$/u;

/**
 * The name one output is read back by: its path below its package's directory, past its first
 * directory where it names one, without its extension; empty for an output outside it.
 */
export function outputName(dir: string, output: string): string {
  const below = relativePath(dir, output) ?? "";
  return below.slice(below.indexOf("/") + 1).replace(SOURCE_EXTENSION, "");
}

/**
 * The names a source of one output may have, the likeliest first: the {@link outputName},
 * then without each of its directories from the first on, which a build adds for a format
 * (`esm/index`), then its last part without what follows its first dot (`index.min`), and
 * `index` for an output named as its package is, whatever separates the words.
 */
function sourceNames(dir: string, output: string, packageName: unknown): readonly string[] {
  const parts = outputName(dir, output).split("/");
  const below = parts.map((_, at) => parts.slice(at).join("/"));
  if (output.includes(SUBPATH_WILDCARD)) {
    return below;
  }
  const plain = parts.at(-1)?.split(".")[0] ?? "";
  const letters = (text: string): string => text.toLowerCase().replaceAll(/[^a-z0-9]/gu, "");
  const written = typeof packageName === "string" ? packageName : "";
  const own = [written, written.split("/").at(-1) ?? ""].some(
    (one) => one !== "" && letters(one) === letters(plain),
  );
  return [...below, plain, ...(own ? ["index"] : [])];
}

/** Files by the last part of their name without its extension, so a name is looked up and not searched. */
export type FilesByName = (name: string) => readonly string[];

/** The lookup over some files, each absolute; a wildcard's name answers every file. */
export function filesByName(files: Iterable<string>): FilesByName {
  const all = [...files].filter((file) => !DECLARATION_FILE.test(file));
  const named = Map.groupBy(all, (file) => lastPart(file.replace(SOURCE_EXTENSION, "")));
  return (name) => (name.includes(SUBPATH_WILDCARD) ? all : (named.get(lastPart(name)) ?? []));
}

function lastPart(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1);
}

/** The package one output belongs to. */
interface OutputPackage {
  /** Its directory, absolute. */
  readonly dir: string;
  /** The `name` its manifest gives, as written. */
  readonly name: unknown;
  /** Whether one file below the directory is the package's own. */
  readonly holds: (file: string) => boolean;
}

/**
 * The files of `files` one output is built from as far as names tell: of the first of the
 * {@link sourceNames} that ends a file's path at a directory boundary, the files the fewest
 * directories down, the one in `src` alone where it is among them; none for a path that is
 * no output but a source's own. A name holding the
 * wildcard of a subpath pattern stands for every file of `src` it matches.
 */
export function sourcesNamed(
  { dir, name, holds }: OutputPackage,
  output: string,
  files: FilesByName,
): readonly string[] {
  if (SOURCE_ONLY.test(output)) {
    return [];
  }
  for (const named of sourceNames(dir, output, name).filter((one) => one !== "")) {
    const sources = files(named).flatMap((file) => {
      const below = relativePath(dir, file);
      return below === undefined ? [] : [{ file, stem: below.replace(SOURCE_EXTENSION, "") }];
    });
    if (named.includes(SUBPATH_WILDCARD)) {
      const matched = sources.filter(
        ({ file, stem }) => matchesSubpath(`${SOURCE_DIRECTORY}/${named}`, stem) && holds(file),
      );
      if (matched.length > 0) {
        return matched.map(({ file }) => file);
      }
      continue;
    }
    const found = sources.filter(
      ({ file, stem }) => (stem === named || stem.endsWith(`/${named}`)) && holds(file),
    );
    const depth = Math.min(...found.map(({ stem }) => stem.split("/").length));
    const nearest = found.filter(({ stem }) => stem.split("/").length === depth);
    const usual = nearest.filter(({ stem }) => stem === `${SOURCE_DIRECTORY}/${named}`);
    if (nearest.length > 0) {
      return (usual.length > 0 ? usual : nearest).map(({ file }) => file);
    }
  }
  return [];
}
