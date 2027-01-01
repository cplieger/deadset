import { rmSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { writeProject } from "../__test-helpers__/projects.ts";
import { EXIT_CLEAN, EXIT_FAILURE } from "./contract/contract.generated.ts";
import { decodeRecord, encodeRecord, frame, FrameReader, type RecordValue } from "./graph/frame.ts";
import { nodeHost } from "./node-host.ts";
import { readRequest, worker } from "./worker.ts";

type Sent = { readonly type: string } & Readonly<Record<string, RecordValue>>;

/** The request stream of `records`, cut into chunks of `size` bytes. */
async function* streamOf(records: readonly Sent[], size = 7): AsyncGenerator<Uint8Array> {
  const bytes = Buffer.concat(records.map((one) => frame(encodeRecord(one))));
  for (let at = 0; at < bytes.length; at += size) {
    await Promise.resolve();
    yield bytes.subarray(at, at + size);
  }
}

function chunk(document: string, text: string, index: number, total: number): Sent {
  return { type: "request", document, text, index, total };
}

const END: Sent = { type: "end-request" };

describe("readRequest", () => {
  it("joins each document's chunks in their numbering", async () => {
    const request = await readRequest(
      streamOf([
        chunk("scope", "{", 0, 2),
        chunk("scope", "}", 1, 2),
        chunk("config", "c", 0, 1),
        { ...END, evidence: true },
      ]),
    );

    expect(request).toEqual({ scope: "{}", config: "c", evidence: true });
  });

  it.each([
    ["a chunk out of its numbering", [chunk("scope", "a", 1, 2), END], "out of its numbering"],
    [
      "a chunk past its total",
      [chunk("scope", "a", 0, 1), chunk("scope", "b", 1, 1), END],
      "out of its numbering",
    ],
    [
      "a changed total",
      [chunk("scope", "a", 0, 2), chunk("scope", "b", 1, 3), END],
      "out of its numbering",
    ],
    [
      "the scope after the configuration",
      [chunk("config", "a", 0, 1), chunk("scope", "b", 0, 1), END],
      "out of its numbering",
    ],
    [
      "a document cut short",
      [chunk("scope", "a", 0, 2), chunk("config", "b", 0, 1), END],
      "no complete scope",
    ],
    ["a document missing", [chunk("scope", "a", 0, 1), END], "no complete config"],
    ["an unknown document", [chunk("other", "a", 0, 1), END], "names no document"],
    [
      "a record after end-request",
      [chunk("scope", "", 0, 1), chunk("config", "", 0, 1), END, END],
      "after end-request",
    ],
    ["a record of another type", [{ type: "hello", build: "x" }], "in the request"],
    ["no end-request", [chunk("scope", "", 0, 1), chunk("config", "", 0, 1)], "before end-request"],
  ] as const)("refuses %s", async (_name, records, reason) => {
    await expect(readRequest(streamOf(records))).rejects.toThrow(reason);
  });
});

describe("worker", () => {
  it("sends hello, then a failure record of its class for a request it refuses, and exits 3", async () => {
    const written: Uint8Array[] = [];
    const code = await worker(
      streamOf([chunk("scope", "", 0, 1)]),
      {
        write: (bytes) => Promise.resolve(void written.push(bytes)),
        diagnose: () => {
          throw new Error("a refused request has no diagnostic");
        },
      },
      nodeHost(),
      "2.0.0-dev.999",
    );
    const reader = new FrameReader();
    const records = written.flatMap((bytes) => reader.push(bytes)).map(decodeRecord);

    expect(code).toBe(EXIT_FAILURE);
    expect(records[0]).toEqual({ type: "hello", build: "2.0.0-dev.999" });
    expect(records[1]).toMatchObject({ type: "failure", class: "product-fault" });
    expect(String((records[1]?.["lines"] as readonly string[])[0])).toMatch(
      /^run failure: product-fault: .*before end-request/u,
    );
    expect(records).toHaveLength(2);
  });

  it("states what an exemption rests on where the request asks for it, and only there", async () => {
    const root = writeProject({
      "package.json": '{ "name": "@example/app", "bin": "./cli.js" }\n',
      "tsconfig.json": '{ "files": ["cli.ts"] }\n',
      "cli.ts":
        "class Box {\n  toJSON(): number {\n    return 1;\n  }\n}\nconsole.log(JSON.stringify(new Box()));\n",
    });
    const evidence = async (end: Sent): Promise<unknown[]> => {
      const written: Uint8Array[] = [];
      const code = await worker(
        streamOf([
          chunk("scope", "", 0, 1),
          chunk("config", '{ "target": { "kind": "application" } }', 0, 1),
          end,
        ]),
        { write: (bytes) => Promise.resolve(void written.push(bytes)), diagnose: () => undefined },
        { ...nodeHost(), workingDirectory: () => root },
        "2.0.0-dev.999",
      );
      expect(code).toBe(EXIT_CLEAN);
      const reader = new FrameReader();
      return written
        .flatMap((bytes) => reader.push(bytes))
        .map(decodeRecord)
        .flatMap((record) => (record["evidence"] === undefined ? [] : [record["evidence"]]));
    };

    expect(await evidence(END)).toEqual([]);
    expect(await evidence({ ...END, evidence: true })).toEqual([
      {
        ref: "ts://@example/app/cli.ts#Box.toJSON",
        kind: "method",
        class: "serialization-contract",
        detail: "passed to JSON.stringify",
        at: { path: "cli.ts", line: 2, column: 3 },
        site: { path: "cli.ts", line: 6, column: 28 },
        as: "kept",
        while: ["ts://@example/app/cli.ts#"],
      },
    ]);
    rmSync(root, { recursive: true, force: true });
  });

  it("ends a run in which the machine refused a read, naming the file", async () => {
    const written: Uint8Array[] = [];
    const root = writeProject({
      "package.json": '{ "name": "@example/app", "bin": "./cli.js" }\n',
      "tsconfig.json": '{ "files": ["cli.ts"] }\n',
      "cli.ts": "export const used = 1;\n",
    });
    const platform = nodeHost();
    const code = await worker(
      streamOf([
        chunk("scope", "", 0, 1),
        chunk("config", '{ "target": { "kind": "application" } }', 0, 1),
        END,
      ]),
      { write: (bytes) => Promise.resolve(void written.push(bytes)), diagnose: () => undefined },
      {
        ...platform,
        workingDirectory: () => root,
        readFile: (path, limit) => {
          if (path === join(root, "package.json")) {
            throw Object.assign(new Error(`EMFILE: too many open files, open '${path}'`), {
              code: "EMFILE",
            });
          }
          return platform.readFile(path, limit);
        },
      },
      "2.0.0-dev.999",
    );
    rmSync(root, { recursive: true, force: true });
    const reader = new FrameReader();
    const records = written.flatMap((bytes) => reader.push(bytes)).map(decodeRecord);

    expect(code).toBe(EXIT_FAILURE);
    expect(records[1]).toMatchObject({ type: "failure", class: "unreadable-source" });
    expect(String((records[1]?.["lines"] as readonly string[])[0])).toContain("package.json");
  });
});
