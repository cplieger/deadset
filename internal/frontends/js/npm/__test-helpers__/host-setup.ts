import { execFileSync } from "node:child_process";
import {
  chmodSync,
  cpSync,
  mkdirSync,
  mkdtempSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import type { TestProject } from "vitest/node";
import type {} from "./host.ts";

/** This package's directory, whose sources the staged worker runs. */
const PACKAGE = resolve(fileURLToPath(new URL("..", import.meta.url)));

/** The repository root, where the host's module lives. */
const REPOSITORY = resolve(PACKAGE, "..", "..", "..", "..");

/** The `go version -m` settings and main module version of a built host. */
function stamps(binary: string): {
  readonly version: string;
  readonly settings: Map<string, string>;
} {
  const text = execFileSync("go", ["version", "-m", binary], { encoding: "utf8" });
  const settings = new Map<string, string>();
  let version = "";
  for (const line of text.split("\n")) {
    const fields = line.trim().split("\t");
    if (fields[0] === "mod" && fields[2] !== undefined) {
      version = fields[2];
    }
    if (fields[0] === "build" && fields[1] !== undefined) {
      const at = fields[1].indexOf("=");
      if (at > 0) {
        settings.set(fields[1].slice(0, at), fields[1].slice(at + 1));
      }
    }
  }
  return { version, settings };
}

/**
 * The build identity of a host built from this checkout, as cmd/deadset's buildIdentity
 * names it: a clean build of a release tag is the tag without its v, any other checkout
 * build devel+<commit>, +dirty when the tree had changes.
 */
function identityOf(binary: string): string {
  const { version, settings } = stamps(binary);
  const revision = settings.get("vcs.revision");
  if (revision === undefined) {
    throw new Error(
      `the host built at ${binary} carries no commit stamp; build it from a git checkout`,
    );
  }
  if (settings.get("vcs.modified") === "true") {
    return `devel+${revision}+dirty`;
  }
  const release = /^v(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)$/u.exec(version);
  if (release?.[1] !== undefined && !/\d{14}-[0-9a-f]{12}$/u.test(release[1])) {
    return release[1];
  }
  return `devel+${revision}`;
}

/**
 * Builds the host from the repository (or takes `DEADSET`'s) and stages this package's
 * worker for it: a copy of its sources whose build identity is the host's, started by a
 * `deadset-ts` script on a search path of its own, so the tests analyze through the
 * host's one published report.
 */
export default function setup(project: TestProject): () => void {
  const dir = mkdtempSync(join(tmpdir(), "deadset-ts-host-"));
  const given = process.env["DEADSET"];
  const host = given ?? join(dir, "deadset");
  if (given === undefined) {
    execFileSync("go", ["build", "-o", host, "./cmd/deadset"], {
      cwd: REPOSITORY,
      stdio: "inherit",
    });
  }
  const staged = join(dir, "worker");
  for (const part of ["bin", "src"]) {
    cpSync(join(PACKAGE, part), join(staged, part), { recursive: true });
  }
  cpSync(join(PACKAGE, "package.json"), join(staged, "package.json"));
  symlinkSync(join(PACKAGE, "node_modules"), join(staged, "node_modules"));
  const build = identityOf(host);
  writeFileSync(join(staged, "src", "build-id.json"), `${JSON.stringify({ build })}\n`);
  const bin = join(dir, "bin");
  mkdirSync(bin);
  const script = join(bin, "deadset-ts");
  const quoted = (word: string): string => `'${word.replaceAll("'", `'\\''`)}'`;
  const entry = join(staged, "bin", "deadset-ts.ts");
  writeFileSync(script, `#!/bin/sh\nexec ${quoted(process.execPath)} ${quoted(entry)} "$@"\n`);
  chmodSync(script, 0o700);
  project.provide("deadsetHost", host);
  project.provide("deadsetBuild", build);
  project.provide("deadsetPath", [bin, process.env["PATH"] ?? ""].join(delimiter));
  return () => {
    rmSync(dir, { recursive: true, force: true });
  };
}
