/**
 * The worker the host runs for this language (contract/grammar/graph.md "Transfer"): it
 * sends `hello` with its build identity, reads the request on standard input, analyzes
 * the target the request names, and sends the graph as frames on standard output. A
 * setup failure is one `failure` record and the failure exit code.
 */

import { EXIT_CLEAN, EXIT_FAILURE } from "./contract/contract.generated.ts";
import { kindOf, REPOSITORY_DOCUMENT, type Inputs } from "./config.ts";
import { diagnostics } from "./diagnostics.ts";
import { FailureExit, failureExit, failureLines, productFault } from "./failure.ts";
import { graphTransfer } from "./graph/emit.ts";
import { decodeRecord, encodeRecord, frame, FrameReader, type RecordValue } from "./graph/frame.ts";
import type { Host } from "./host.ts";
import { productionMode, runAnalysis } from "./analysis.ts";
import { moduleIdentity } from "./load/discover.ts";
import { joinPath, resolvePath } from "./paths.ts";
import { message } from "./product.ts";
import { resolve } from "./resolve.ts";
import { parseScope, scopeForDir } from "./scope.ts";
import { openEngine, type Engine, type EngineOptions } from "./session.ts";
import { UsageError } from "./usage.ts";

/**
 * The documents one request carries, each the text the host would write to a file, and
 * whether the host asks for what each exemption rests on.
 */
interface Request {
  readonly scope: string;
  readonly config: string;
  readonly evidence: boolean;
}

/**
 * Where the worker's frames go, each write resolving once the bytes are taken, and where
 * each diagnostic line goes, which the host relays as this front end's.
 */
interface Output {
  write(bytes: Uint8Array): Promise<void>;
  diagnose(line: string): void;
}

/** The documents a request names, in the order the host sends them. */
const DOCUMENTS = ["scope", "config"] as const;

/** How many bytes of frames the worker gathers before it writes them. */
const FLUSH_AT = 1 << 20;

/**
 * The request the records of `input` carry: each document's chunks numbered from 0,
 * the scope document's before the configuration's, then `end-request` and nothing after.
 */
export async function readRequest(input: AsyncIterable<Uint8Array>): Promise<Request> {
  const reader = new FrameReader();
  const texts = new Map<string, string[]>();
  const totals = new Map<string, number>();
  const state = { ended: false, evidence: false };
  const take = (payload: Uint8Array): void => {
    const record = decodeRecord(payload);
    if (state.ended) {
      throw new SyntaxError(`a ${record.type} record after end-request`);
    }
    if (record.type === "end-request") {
      state.ended = true;
      state.evidence = record["evidence"] === true;
      return;
    }
    if (record.type !== "request") {
      throw new SyntaxError(`a ${record.type} record in the request`);
    }
    const { document, text, index, total } = record;
    const order = DOCUMENTS.indexOf(document as (typeof DOCUMENTS)[number]);
    if (
      order < 0 ||
      typeof text !== "string" ||
      typeof index !== "number" ||
      typeof total !== "number"
    ) {
      throw new SyntaxError(
        `a request record for ${JSON.stringify(document)} that names no document chunk`,
      );
    }
    const name = DOCUMENTS[order] ?? "";
    const later = DOCUMENTS.slice(order + 1).find((one) => texts.has(one));
    const held = texts.get(name) ?? [];
    if (
      later !== undefined ||
      index !== held.length ||
      index >= total ||
      (totals.get(name) ?? total) !== total
    ) {
      throw new SyntaxError(
        `the ${name} chunk ${String(index)} of ${String(total)} is out of its numbering`,
      );
    }
    texts.set(name, [...held, text]);
    totals.set(name, total);
  };
  for await (const chunk of input) {
    for (const payload of reader.push(chunk)) {
      take(payload);
    }
  }
  reader.end();
  if (!state.ended) {
    throw new SyntaxError("the request ends before end-request");
  }
  const joined = DOCUMENTS.map((name) => {
    const held = texts.get(name);
    if (held === undefined || held.length !== totals.get(name)) {
      throw new SyntaxError(`the request carries no complete ${name} document`);
    }
    return held.join("");
  });
  return { scope: joined[0] ?? "", config: joined[1] ?? "", evidence: state.evidence };
}

/**
 * Every payload of the graph of the target `request` names, and the run's diagnostic
 * lines, run in the working directory, which is the target root: the scope document's
 * relative paths resolve against it, and an empty scope document is the target root alone.
 */
function analyzeRequest(
  host: Host,
  request: Request,
  openClient: (options: EngineOptions) => Engine = openEngine,
): { readonly payloads: readonly Uint8Array[]; readonly lines: readonly string[] } {
  const inputs: Inputs =
    request.config === ""
      ? {}
      : { repository: { text: request.config, label: REPOSITORY_DOCUMENT } };
  const { config } = resolve(inputs);
  const root = host.workingDirectory();
  const scope =
    request.scope === "" ? scopeForDir(host, root) : parseScope(request.scope, "scope", root);
  const engine = openClient({
    collectTiming: false,
    components: { extensions: config.ts.component_extensions, host },
  });
  try {
    const analysis = runAnalysis(engine, host, scope, config, productionMode(config));
    const target = scope.target.path;
    const { payloads } = graphTransfer(
      analysis,
      { readFile: (path) => host.readFile(joinPath(target, path)) },
      {
        kind: kindOf(config.target.kind),
        identity: moduleIdentity(host, scope.target),
        root: resolvePath(root, target),
        evidence: request.evidence,
      },
    );
    return { payloads, lines: diagnostics(analysis.run, resolvePath(root, target)) };
  } finally {
    engine.close();
  }
}

/**
 * The failure record a thrown value is. The host validated the request's documents,
 * so a refusal of one is this worker disagreeing with the host, a product fault.
 */
function failureRecord(error: unknown): { readonly type: string } & Record<string, RecordValue> {
  const failed =
    error instanceof FailureExit
      ? error
      : productFault(
          error instanceof UsageError
            ? `refuses the request the host validated: ${error.message}`
            : `meets an error none of its classes names: ${message(error)}`,
        );
  return {
    type: "failure",
    class: failed.failures[0].failureClass,
    lines: failureLines(failed.failures),
  };
}

/** The errors of a machine out of a resource, or of a read the device failed. */
const REFUSALS: ReadonlySet<unknown> = new Set(["EMFILE", "ENFILE", "EAGAIN", "ENOMEM", "EIO"]);

/**
 * `host`, keeping the first read the machine refuses. The analysis reads a file it cannot
 * open as an absent one, which a refusal does not say, so a run that met one ends.
 */
function watched(host: Host): {
  readonly host: Host;
  readonly refusal: () => FailureExit | undefined;
} {
  let refused: unknown;
  const kept = <T>(read: () => T): T => {
    try {
      return read();
    } catch (error: unknown) {
      if (error instanceof Error && "code" in error && REFUSALS.has(error.code)) {
        refused ??= error;
      }
      throw error;
    }
  };
  return {
    host: {
      ...host,
      readFile: (path, limit) => kept(() => host.readFile(path, limit)),
      readDirectory: (path) => kept(() => host.readDirectory(path)),
      kindOf: (path) => kept(() => host.kindOf(path)),
      realPath: (path) => kept(() => host.realPath(path)),
    },
    refusal: () =>
      refused === undefined
        ? undefined
        : failureExit(
            "unreadable-source",
            `the machine refused the run a resource it needs, so the run ends rather than answer from what it could read: ${message(refused)}; run it again with fewer programs at once on the machine`,
          ),
  };
}

/**
 * Runs the worker: `hello` naming `build`, then the graph of the request `input`
 * carries, or one failure record. It returns the exit code.
 */
export async function worker(
  input: AsyncIterable<Uint8Array>,
  output: Output,
  host: Host,
  build: string,
  openClient: (options: EngineOptions) => Engine = openEngine,
): Promise<number> {
  await output.write(frame(encodeRecord({ type: "hello", build })));
  let payloads: readonly Uint8Array[];
  const watch = watched(host);
  try {
    const analyzed = analyzeRequest(watch.host, await readRequest(input), openClient);
    const refused = watch.refusal();
    if (refused !== undefined) {
      throw refused;
    }
    payloads = analyzed.payloads;
    for (const line of analyzed.lines) {
      output.diagnose(line);
    }
  } catch (error: unknown) {
    await output.write(frame(encodeRecord(failureRecord(watch.refusal() ?? error))));
    return EXIT_FAILURE;
  }
  let pending: Uint8Array[] = [];
  let size = 0;
  const flush = async (): Promise<void> => {
    if (pending.length > 0) {
      await output.write(Buffer.concat(pending));
      pending = [];
      size = 0;
    }
  };
  for (const payload of payloads) {
    const framed = frame(payload);
    pending.push(framed);
    size += framed.length;
    if (size >= FLUSH_AT) {
      await flush();
    }
  }
  await flush();
  return EXIT_CLEAN;
}
