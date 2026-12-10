import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

/**
 * Helpers over the committed fixtures. They live outside `src/` because a module
 * under `src/` that the exported surface does not reach is published and
 * unreachable, which the publish-surface check reports; `tsconfig.test.json` is
 * what type-checks this directory.
 */

/** This package's root. */
export const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");

/** The repository holding this package, at internal/frontends/js/npm below it. */
export const REPOSITORY = resolve(ROOT, "..", "..", "..", "..");

/** Where the repository keeps each tree a test names by the first part of its path. */
const CANONICAL: Readonly<Record<string, string>> = {
  contract: "contract",
  corpus: join("corpus", "fixtures"),
  vectors: join("internal", "contract", "testdata", "vectors"),
  examples: join("internal", "contract", "testdata", "examples"),
  frames: join("internal", "frontend", "testdata", "frames"),
};

/** One path below the fixtures directory, or below the repository's home of its tree. */
export function fixture(...parts: readonly string[]): string {
  const [tree = "", ...rest] = parts;
  const home = CANONICAL[tree];
  return home === undefined ? join(ROOT, "fixtures", ...parts) : join(REPOSITORY, home, ...rest);
}

/** The text of one committed fixture. */
export function readFixture(...parts: readonly string[]): string {
  return readFileSync(fixture(...parts), "utf8");
}

/** One document of the repository's Contract, decoded. */
export function contractDocument(name: string): Record<string, unknown> {
  return JSON.parse(readFixture("contract", name)) as Record<string, unknown>;
}

/** The published configuration vector cases, in ascending order. */
export function configVectorCases(): string[] {
  return readdirSync(fixture("vectors", "config"), { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => entry.name)
    .sort();
}

/** The text of one file of one vector case, or undefined when the case has none. */
export function vectorFile(name: string, file: string): string | undefined {
  try {
    return readFixture("vectors", "config", name, file);
  } catch {
    return undefined;
  }
}

/** One row of the Contract's index of refused documents. */
export interface Negative {
  readonly file: string;
  readonly schema: string;
  readonly constraint: string;
  readonly instance_path: string;
  readonly violates: string;
}

/** The rows of the Contract's index of refused documents whose schema is `schema`. */
export function negatives(schema: string): Negative[] {
  const index = JSON.parse(readFixture("examples", "negatives", "index.json")) as {
    negatives: Negative[];
  };
  return index.negatives.filter((row) => row.schema === schema);
}

/** The text of one refused document. */
export function negativeDocument(file: string): string {
  return readFixture("examples", "negatives", file);
}

/** The Contract's accepted scope documents, each by its file name, in ascending order. */
export function scopeExamples(): { file: string; text: string }[] {
  return readdirSync(fixture("examples", "scope"))
    .sort()
    .map((file) => ({ file, text: readFixture("examples", "scope", file) }));
}
