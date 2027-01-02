import { CONTRACT_VERSION } from "./contract/contract.generated.ts";
import { spawnSync } from "node:child_process";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join, relative } from "node:path";
import { describe, expect, it } from "vitest";
import { contractDocument, ROOT } from "../__test-helpers__/fixtures.ts";

const SEMANTIC_VERSION = /^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$/u;

/** Every file below one directory, as paths relative to it, in ascending order. */
function filesUnder(dir: string): string[] {
  const found: string[] = [];
  const walk = (at: string): void => {
    for (const entry of readdirSync(at, { withFileTypes: true })) {
      const path = join(at, entry.name);
      if (entry.isDirectory()) {
        walk(path);
        continue;
      }
      found.push(relative(dir, path));
    }
  };
  walk(dir);
  return found.sort();
}

/**
 * The build's own emit, into a temporary directory laid out the way an install is:
 * the emitted tree below `dist/` and the manifest at the root above it, which is
 * what the Node host's walk climbs. The compiler emits in about a tenth of a
 * second, which is what makes the emit itself the thing these tests read rather
 * than a claim about it.
 */
function emitInto(root: string): void {
  const built = spawnSync(join(ROOT, "node_modules", ".bin", "tsc"), [
    "-p",
    join(ROOT, "tsconfig.build.json"),
    "--outDir",
    join(root, "dist"),
  ]);

  expect(
    { status: built.status, output: built.stdout?.toString() ?? "" },
    "the build project emits",
  ).toEqual({ status: 0, output: "" });
}

/** A program printing the build identity the emitted Node host reads. */
function writeProbe(root: string): string {
  const probe = join(root, "probe.mjs");
  writeFileSync(
    probe,
    'import { buildIdentity } from "./dist/src/node-host.js";\n' +
      "process.stdout.write(buildIdentity());\n",
  );
  return probe;
}

describe("the emitted tree", () => {
  it("carries no manifest, so nothing reads a copy of one", () => {
    const root = mkdtempSync(join(tmpdir(), "deadset-ts-emit-"));
    try {
      emitInto(root);

      expect(
        filesUnder(join(root, "dist")).filter((path) => path.endsWith("package.json")),
      ).toEqual([]);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  it("names the commit prepack wrote, and the version once a release gave the package one", () => {
    const root = mkdtempSync(join(tmpdir(), "deadset-ts-walk-"));
    try {
      emitInto(root);
      copyFileSync(join(ROOT, "package.json"), join(root, "package.json"));
      mkdirSync(join(root, "src"));
      writeFileSync(join(root, "src", "build-id.json"), '{"build":"devel+0123"}\n');
      const probe = writeProbe(root);

      // From a working directory with no manifest above it, so the package the walk
      // finds is the one above the emitted file and not the one the caller stood in.
      const ran = spawnSync(process.execPath, [probe], { cwd: tmpdir() });

      expect(ran.stdout.toString(), ran.stderr.toString()).toBe("devel+0123");

      const manifest = JSON.parse(readFileSync(join(root, "package.json"), "utf8")) as object;
      writeFileSync(
        join(root, "package.json"),
        JSON.stringify({ ...manifest, version: "2.0.0-dev.999" }),
      );
      const numbered = spawnSync(process.execPath, [probe], { cwd: tmpdir() });

      expect(numbered.stdout.toString(), numbered.stderr.toString()).toBe("2.0.0-dev.999");
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  it("names no host's identity where the package was never packed", () => {
    const root = mkdtempSync(join(tmpdir(), "deadset-ts-unpacked-"));
    try {
      emitInto(root);
      copyFileSync(join(ROOT, "package.json"), join(root, "package.json"));
      const ran = spawnSync(process.execPath, [writeProbe(root)], { cwd: tmpdir() });

      expect(ran.stdout.toString(), ran.stderr.toString()).toBe("unbuilt");
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
});

describe("the Contract version", () => {
  it("is a semantic version", () => {
    expect(CONTRACT_VERSION).toMatch(SEMANTIC_VERSION);
  });

  it("is the one the repository's Contract carries", () => {
    expect(contractDocument("contract.json")["contract_version"]).toBe(CONTRACT_VERSION);
  });
});
