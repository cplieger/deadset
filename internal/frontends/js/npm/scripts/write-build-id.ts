import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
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
export const BUILD_ID = join("src", "build-id.json");

/** How the identity is read from a checkout. */
export interface Checkout {
  readonly head: () => string;
  readonly dirty: () => boolean;
}

/**
 * The identity of a pack: the version when a release set one, else devel+ the
 * checkout's commit, +dirty when the tree had changes. The tree is read before the
 * file is written, and the file is ignored, so the write never makes it dirty.
 */
export function buildId(version: string, checkout: Checkout): string {
  if (version !== PLACEHOLDER) {
    return version;
  }
  return `devel+${checkout.head()}${checkout.dirty() ? "+dirty" : ""}`;
}

function git(root: string, ...args: string[]): string {
  return execFileSync("git", ["-C", root, ...args], { encoding: "utf8" });
}

/** Writes the identity of the package at `root` and returns it. */
export function writeBuildId(root: string): string {
  const manifest = JSON.parse(readFileSync(join(root, "package.json"), "utf8")) as {
    version?: unknown;
  };
  if (typeof manifest.version !== "string") {
    throw new TypeError("package.json has no version");
  }
  const id = buildId(manifest.version, {
    head: () => git(root, "rev-parse", "HEAD").trim(),
    dirty: () => git(root, "status", "--porcelain").trim() !== "",
  });
  writeFileSync(join(root, BUILD_ID), `${JSON.stringify({ build: id })}\n`);
  return id;
}

if (process.argv[1] !== undefined && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  writeBuildId(resolve(fileURLToPath(new URL(".", import.meta.url)), ".."));
}
