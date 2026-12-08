import { execFileSync } from "node:child_process";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { availableParallelism, tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { REPOSITORY, ROOT } from "../__test-helpers__/fixtures.ts";

/** The bound on the whole run, which analyzes every rendering up to three times. */
const CORPUS_TIMEOUT = 900_000;

/**
 * The corpus runner, `deadset-corpus`: the binary `DEADSET_CORPUS` names, and
 * otherwise this repository's own `tools/corpus`, run through the Go toolchain.
 */
function runner(): readonly string[] {
  const built = process.env["DEADSET_CORPUS"];
  if (built !== undefined && built !== "") {
    return [built];
  }
  return ["go", "-C", REPOSITORY, "run", "./tools/corpus"];
}

interface Results {
  readonly result: string;
  readonly totals: { readonly fixtures: number };
  readonly fixtures: readonly {
    readonly fixture: string;
    readonly result: string;
    readonly message?: string;
    readonly expectations: readonly {
      readonly symbol: string;
      readonly result: string;
      readonly message?: string;
    }[];
    readonly unexpected: readonly { file: string; line: number; report: string }[];
  }[];
}

/** Every fixture of this checkout's corpus whose expectation file lists TypeScript, by name. */
function typescriptFixtures(): string[] {
  const fixtures = join(REPOSITORY, "corpus", "fixtures");
  return readdirSync(fixtures)
    .filter((name) => {
      const expect = JSON.parse(readFileSync(join(fixtures, name, "expect.json"), "utf8")) as {
        readonly languages: readonly string[];
      };
      return expect.languages.includes("ts");
    })
    .sort();
}

/** Every failed expectation, failed fixture and finding no row names, one line each. */
function failures(results: Results): string[] {
  return results.fixtures
    .filter((row) => row.result !== "pending")
    .flatMap((row) => [
      ...(row.result === "fail" && row.message !== undefined
        ? [`${row.fixture}: ${row.message}`]
        : []),
      ...row.expectations
        .filter((one) => one.result === "fail")
        .map((one) => `${row.fixture} ${one.symbol}: ${one.message ?? ""}`),
      ...row.unexpected.map(
        (one) =>
          `${row.fixture}: ${one.report} at ${one.file}:${String(one.line)}, which no expectation names`,
      ),
    ]);
}

describe("the corpus, answered through the analyzer's command line", () => {
  const scratch = mkdtempSync(join(tmpdir(), "deadset-ts-corpus-"));
  let results: Results;

  beforeAll(() => {
    const [command = "", ...args] = runner();
    const out = join(scratch, "results.json");
    try {
      execFileSync(
        command,
        [
          ...args,
          "run",
          "--language=ts",
          `--jobs=${String(availableParallelism())}`,
          `--out=${out}`,
          "--",
          process.execPath,
          join(ROOT, "bin", "deadset-ts.ts"),
        ],
        { cwd: ROOT, stdio: ["ignore", "ignore", "pipe"] },
      );
    } catch (error) {
      if ((error as { status?: number }).status !== 1) {
        throw error;
      }
    }
    results = JSON.parse(readFileSync(out, "utf8")) as Results;
  }, CORPUS_TIMEOUT);

  afterAll(() => {
    rmSync(scratch, { recursive: true, force: true });
  });

  it("answers every fixture holding a TypeScript expectation, the pending ones included", () => {
    expect(results.fixtures.map((row) => row.fixture).sort()).toEqual(typescriptFixtures());
  });

  it("fails no expectation and no fixture outside the pending ones, so the corpus passes", () => {
    expect(failures(results)).toEqual([]);
    expect(results.result).toBe("pass");
  });
});

describe("the command-line vectors naming this analyzer", () => {
  it(
    "fail in none, a pending case reporting what it awaits",
    () => {
      const [command = "", ...args] = runner();
      const out = execFileSync(
        command,
        [
          ...args,
          "cases",
          "--product=deadset-ts",
          "--",
          process.execPath,
          join(ROOT, "bin", "deadset-ts.ts"),
        ],
        { cwd: ROOT, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] },
      );
      const failed = out.split("\n").filter((line) => line.startsWith("fail\t"));

      expect(out).not.toBe("");
      expect(failed).toEqual([]);
    },
    CORPUS_TIMEOUT,
  );
});
