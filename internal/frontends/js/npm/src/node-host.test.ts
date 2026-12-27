import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, truncateSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, expect, test } from "vitest";
import { nodeHost } from "./node-host.ts";

let directory = "";

beforeEach(() => {
  directory = mkdtempSync(join(tmpdir(), "node-host-"));
});

afterEach(() => {
  rmSync(directory, { recursive: true, force: true });
});

test("a file is read whole, characters of several bytes included", () => {
  const path = join(directory, "a.ts");
  const text = `export const word = "é漢😀";\n`.repeat(5000);
  writeFileSync(path, text);
  expect(nodeHost().readFile(path)).toBe(text);
});

test("a file past the limit is refused by its name", () => {
  const path = join(directory, "big.ts");
  writeFileSync(path, "");
  truncateSync(path, 128 * 1024 * 1024 + 1);
  expect(() => nodeHost().readFile(path)).toThrow(`${path} is larger than 134217728 bytes`);
});

test.skipIf(process.platform === "win32")(
  "a pipe under a source's name is refused without waiting for its writer",
  () => {
    const path = join(directory, "pipe.ts");
    execFileSync("mkfifo", [path]);
    expect(() => nodeHost().readFile(path)).toThrow(`${path} is not a regular file`);
  },
);
