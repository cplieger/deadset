import { readdirSync, readFileSync, rmSync } from "node:fs";
import { join, relative, sep } from "node:path";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "./node-host.ts";
import { REPOSITORY } from "../__test-helpers__/fixtures.ts";
import { TSCONFIG, writeProject } from "../__test-helpers__/projects.ts";
import { readEmitterRun } from "./analysis.ts";
import { DETECTORS } from "./exemptions/detectors.ts";
import { scopeForDir } from "./scope.ts";
import { openEngine } from "./session.ts";
import { resolveIsolated } from "../__test-helpers__/isolated.ts";

/** The bound on one case, each of which loads a whole target. */
const LOAD_TIMEOUT = 60_000;

/** The target and installed files of one corpus fixture's TypeScript rendering, as a project's files. */
function renderingOf(fixture: string): Record<string, string> {
  const root = join(REPOSITORY, "corpus", "fixtures", fixture, "ts");
  const files: Record<string, string> = {};
  for (const [part, below] of [
    ["target", ""],
    ["installed", "node_modules/"],
  ] as const) {
    for (const entry of readdirSync(join(root, part), { recursive: true, withFileTypes: true })) {
      if (entry.isFile()) {
        const at = relative(join(root, part), join(entry.parentPath, entry.name));
        files[`${below}${at.split(sep).join("/")}`] = readFileSync(
          join(entry.parentPath, entry.name),
          "utf8",
        );
      }
    }
  }
  return files;
}

/** The fields the schema reader itself counts as written in a target, by record symbol fragment. */
function readerWrites(files: Readonly<Record<string, string>>): readonly string[] {
  const root = writeProject({
    "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
    "tsconfig.json": TSCONFIG,
    ...files,
  });
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  const { config } = resolveIsolated({
    repository: {
      text: JSON.stringify({
        target: { kind: "application" },
        analysis: { min_confidence: "possible" },
        ts: { entry_files: ["src/main.ts"] },
      }),
      label: "deadset.json",
    },
  });
  const host = nodeHost();
  const read = readEmitterRun(
    openEngine({ collectTiming: false }),
    host,
    scopeForDir(host, root),
    config,
    { production: true },
    DETECTORS,
  );
  return read.projects.flatMap((project) => {
    const fragments = new Map(
      project.configured.symbols.map((one) => [one.id, one.ref.slice(one.ref.indexOf("#") + 1)]),
    );
    return project.schema.written.map((id) => fragments.get(id) ?? id);
  });
}

describe("the schema reads of ts-proto hand code", () => {
  it(
    "writes the fields of the message a receiver-less decode's signature returns, and none of another message's",
    () => {
      const written = readerWrites({
        ...renderingOf("proto-ts-proto-message-fns"),
        "src/main.ts": [
          'import { PingRequest } from "./gen/v1/service.js";',
          "const { decode } = PingRequest;",
          "console.log(decode(new Uint8Array()) === undefined);",
          "",
        ].join("\n"),
      });
      expect([...written].sort()).toEqual(["PingRequest.number", "PingRequest.text"]);
    },
    LOAD_TIMEOUT,
  );
});
