import { execFileSync } from "node:child_process";
import { readFileSync, realpathSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

/**
 * Writes `src/build-id.json`, the build identity the worker names in its hello and the
 * host must equal. `prepack` is its only writer, so `npm pack` and `npm publish` both
 * write it after a release's version edit.
 */

/** The in-tree version, which names no release. */
export const PLACEHOLDER = "0.0.0-devel";

/** The file this script writes, relative to the package root. */
const BUILD_ID = join("src", "build-id.json");

/** The environment input that selects the commit form of a devel identity. */
const DIGITS = "BUILD_ID_DIGITS";

/** How the identity is read from a checkout. */
interface Checkout {
  readonly head: () => string;
  readonly dirty: () => boolean;
}

/**
 * The digits of the commit a devel identity names: all of them when the input is
 * unset or empty, and 12 for `12`, the form a `go install` of a pseudo-version
 * stamps on the host. Any other value is refused: its identity would match no host.
 */
export function commitDigits(value: string | undefined): number | undefined {
  if (value === undefined || value === "") {
    return undefined;
  }
  if (value === "12") {
    return 12;
  }
  throw new RangeError(
    `${DIGITS} is ${JSON.stringify(value.slice(0, 64))}; set it to 12 or leave it unset`,
  );
}

/**
 * The identity of a pack: the version when a release set one, else devel+ the
 * checkout's commit, cut to `digits` when set, +dirty when the tree had changes.
 * The tree is read before the file is written, and the file is ignored, so the
 * write never makes it dirty.
 */
export function buildId(version: string, checkout: Checkout, digits?: number): string {
  if (version !== PLACEHOLDER) {
    return version;
  }
  return `devel+${checkout.head().slice(0, digits)}${checkout.dirty() ? "+dirty" : ""}`;
}

function git(root: string, ...args: string[]): string {
  return execFileSync("git", ["-C", root, ...args], { encoding: "utf8" });
}

/** Writes the identity of the package at `root`. */
function writeBuildId(root: string, digits: number | undefined): void {
  const manifest = JSON.parse(readFileSync(join(root, "package.json"), "utf8")) as {
    version?: unknown;
  };
  if (typeof manifest.version !== "string") {
    throw new TypeError("package.json has no version");
  }
  const id = buildId(
    manifest.version,
    {
      head: () => git(root, "rev-parse", "HEAD").trim(),
      dirty: () => git(root, "status", "--porcelain").trim() !== "",
    },
    digits,
  );
  writeFileSync(join(root, BUILD_ID), `${JSON.stringify({ build: id })}\n`);
}

const self = fileURLToPath(import.meta.url);
if (process.argv[1] !== undefined && realpathSync(process.argv[1]) === realpathSync(self)) {
  writeBuildId(resolve(self, "..", ".."), commitDigits(process.env[DIGITS]));
}
