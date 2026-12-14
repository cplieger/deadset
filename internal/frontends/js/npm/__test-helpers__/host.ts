import { spawnSync } from "node:child_process";
import {
  chmodSync,
  cpSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, dirname, join, relative, resolve, sep } from "node:path";
import { inject } from "vitest";
import { productionMode, runAnalysis, type RunAnalysis } from "../src/analysis.ts";
import { kindOf, REPOSITORY_DOCUMENT } from "../src/config.ts";
import type { Confidence } from "../src/contract/contract.generated.ts";
import type { Finding, Report } from "../src/contract/report.generated.ts";
import type { Detectors } from "../src/exemptions/lifecycle.ts";
import { graphTransfer } from "../src/graph/emit.ts";
import { encodeRecord, frame } from "../src/graph/frame.ts";
import { moduleIdentity } from "../src/load/discover.ts";
import { nodeHost } from "../src/node-host.ts";
import { joinPath } from "../src/paths.ts";
import { resolve as resolveConfig } from "../src/resolve.ts";
import { parseScope, scopeForDir } from "../src/scope.ts";
import { openEngine, type Engine } from "../src/session.ts";
import type { Mode } from "../src/tests/file-class.ts";
import { isolatedDocument, type Serialization } from "./isolated.ts";

declare module "vitest" {
  export interface ProvidedContext {
    /** The host executable every test analyzes with. */
    readonly deadsetHost: string;
    /** The search path the host finds this package's worker on. */
    readonly deadsetPath: string;
    /** The build identity the host's hello check expects of a worker. */
    readonly deadsetBuild: string;
  }
}

/** How one target is analyzed: under which configuration document, beside which consumers. */
export interface AnalyzedBy extends Serialization {
  /** The configuration document, the target's own `deadset.json` when absent. */
  readonly document?: string;
  /** The consumer directories loaded beside the target, none by default. */
  readonly consumers?: readonly string[];
}

/**
 * How one target is read in this process before the host publishes it: by which client,
 * whose questions a test can fail, and under which detectors, the composition's by default.
 */
export interface ReadBy extends AnalyzedBy {
  readonly engine?: Engine;
  readonly detectors?: Detectors;
  /** The mode the run reads references in, the configuration's production mode by default. */
  readonly mode?: Mode;
  /** The lowest confidence the report publishes, the configuration's by default. */
  readonly minConfidence?: Confidence;
  /** Whether the host also publishes the same graph with no exemption record in it. */
  readonly bare?: boolean;
}

/** One run read in this process: what it read, and the report the host published from it. */
export interface ReadRun {
  readonly read: RunAnalysis;
  readonly report: Report;
  /** The report of the same graph with no exemption record, where `bare` asks for it. */
  readonly bare?: Report;
}

/**
 * Where the host analyzes `target` under the configuration `by` names, and its arguments:
 * in place, or a copy holding the document where it differs from the target's own.
 */
interface Prepared {
  readonly dir: string;
  readonly analyzed: string;
  /** The configuration document the run reads, absent where the target has none. */
  readonly document?: string;
  /** The scope document naming the consumers, absent where none is loaded. */
  readonly scope?: string;
  readonly args: readonly string[];
}

function prepare(target: string, by: AnalyzedBy & Pick<ReadBy, "minConfidence">): Prepared {
  const dir = mkdtempSync(join(tmpdir(), "deadset-ts-run-"));
  const ownPath = join(target, "deadset.json");
  const own = existsSync(ownPath) ? readFileSync(ownPath, "utf8") : undefined;
  const given = by.document ?? own;
  const document =
    given === undefined || by.serialization === true ? given : isolatedDocument(given);
  const consumers = (by.consumers ?? []).map((path) => resolve(target, path));
  let analyzed = resolve(target);
  let consumed = consumers;
  const args: string[] = [];
  if (document !== undefined && own === undefined) {
    // A target without a document of its own reads this one as the central configuration,
    // in place, so its links and the installs above it resolve as they do on disk.
    const central = join(dir, "deadset.json");
    writeFileSync(central, document);
    args.push(`--central=${central}`);
  } else if (document !== undefined && document !== own) {
    // The copy holds the consumers too, so a consumer's relative import reads the copy.
    const top = commonDir([analyzed, ...consumers]);
    const tree = join(dir, "tree");
    cpSync(top, tree, { recursive: true });
    analyzed = join(tree, relative(top, analyzed));
    consumed = consumers.map((path) => join(tree, relative(top, path)));
    writeFileSync(join(analyzed, "deadset.json"), document);
  }
  args.unshift("analyze", `--target=${analyzed}`, "--languages=ts", "--formats=json");
  if (by.minConfidence !== undefined) {
    args.push(`--min-confidence=${by.minConfidence}`);
  }
  let scopeFile: string | undefined;
  if (consumed.length > 0) {
    const scope = {
      target: { path: analyzed },
      consumers: consumed.map((path) => ({ path })),
    };
    scopeFile = join(dir, "scope.json");
    writeFileSync(scopeFile, JSON.stringify(scope));
    args.push(`--scope=${scopeFile}`);
  }
  return {
    dir,
    analyzed,
    ...(document === undefined ? {} : { document }),
    ...(scopeFile === undefined ? {} : { scope: scopeFile }),
    args,
  };
}

/** The deepest directory holding every one of `paths`, each absolute. */
function commonDir(paths: readonly string[]): string {
  let top = paths[0] ?? sep;
  while (!paths.every((path) => path === top || path.startsWith(top + sep))) {
    top = dirname(top);
  }
  return top;
}

/** The host's report over one prepared run, its worker found on `path`. */
function published(prepared: Prepared, path: string): Report {
  const ran = spawnSync(inject("deadsetHost"), prepared.args, {
    // From the target, the run's sections name paths below it, as its findings do.
    cwd: prepared.analyzed,
    encoding: "utf8",
    maxBuffer: 1 << 30,
    env: { ...process.env, PATH: path },
  });
  if (ran.status !== 0 && ran.status !== 1) {
    throw new Error(`deadset analyze ended with ${String(ran.status)}: ${ran.stderr}`);
  }
  return JSON.parse(ran.stdout) as Report;
}

/**
 * The report the host publishes for `target`, analyzed as TypeScript alone by the host
 * the global setup built and this package's worker staged beside it. The configuration
 * is `by.document`, else the target's own `deadset.json`, with serialization-contract
 * switched off unless `by` opts in, as `isolated` does; the run reads a copy of the
 * target holding that document, so the tree on disk is never written.
 */
export function reportOf(target: string, by: AnalyzedBy = {}): Report {
  const prepared = prepare(target, by);
  try {
    return published(prepared, inject("deadsetPath"));
  } finally {
    rmSync(prepared.dir, { recursive: true, force: true });
  }
}

/**
 * The report the host publishes for `target` from a graph this process reads, with
 * `by.engine` and `by.detectors` where given: the host starts a `deadset-ts` that replays
 * the frames, so a test can fail the checker's questions and still read the one report.
 */
export function readReportOf(target: string, by: ReadBy = {}): Report {
  return readRunOf(target, by).report;
}

/**
 * {@link readReportOf}, beside what this process read for it: the run's facts, and its
 * merged reference graph with the exemption records its detectors found.
 */
export function readRunOf(target: string, by: ReadBy = {}): ReadRun {
  const prepared = prepare(target, by);
  const host = nodeHost();
  const engine = by.engine ?? openEngine({ collectTiming: false });
  try {
    const { config } = resolveConfig(
      prepared.document === undefined
        ? {}
        : { repository: { text: prepared.document, label: REPOSITORY_DOCUMENT } },
    );
    const scope =
      prepared.scope === undefined
        ? scopeForDir(host, prepared.analyzed)
        : parseScope(readFileSync(prepared.scope, "utf8"), "scope", prepared.dir);
    const analysis = runAnalysis(
      engine,
      host,
      scope,
      config,
      by.mode ?? productionMode(config),
      by.detectors,
    );
    const publishOf = (read: RunAnalysis, name: string): Report => {
      const { payloads } = graphTransfer(
        read,
        { readFile: (path) => host.readFile(joinPath(prepared.analyzed, path)) },
        {
          kind: kindOf(config.target.kind),
          identity: moduleIdentity(host, scope.target),
          root: prepared.analyzed,
        },
      );
      const frames = join(prepared.dir, `${name}.frames`);
      writeFileSync(
        frames,
        Buffer.concat([
          frame(encodeRecord({ type: "hello", build: inject("deadsetBuild") })),
          ...payloads.map((payload) => frame(payload)),
        ]),
      );
      const bin = join(prepared.dir, name);
      mkdirSync(bin);
      const script = join(bin, "deadset-ts");
      writeFileSync(script, `#!/bin/sh\n/bin/cat '${frames}' & /bin/cat >/dev/null\nwait\n`);
      chmodSync(script, 0o700);
      return published(prepared, [bin, process.env["PATH"] ?? ""].join(delimiter));
    };
    const report = publishOf(analysis, "read");
    if (by.bare !== true) {
      return { read: analysis, report };
    }
    const run = { ...analysis.input.run, exempt: [], opened: new Set<string>() };
    const stores = { ...analysis.input.stores, exempt: new Set<string>() };
    const bare = publishOf({ ...analysis, input: { ...analysis.input, run, stores } }, "bare");
    return { read: analysis, report, bare };
  } finally {
    if (by.engine === undefined) {
      engine.close();
    }
    rmSync(prepared.dir, { recursive: true, force: true });
  }
}

/** Every finding the host publishes for `target`, in the report's order. */
export function hostFindings(target: string, by: AnalyzedBy = {}): readonly Finding[] {
  return reportOf(target, by).findings;
}

/** Every finding the host publishes for `target` from a graph this process reads. */
export function readFindings(target: string, by: ReadBy = {}): readonly Finding[] {
  return readReportOf(target, by).findings;
}
