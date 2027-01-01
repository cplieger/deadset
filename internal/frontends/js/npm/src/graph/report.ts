/**
 * What the TypeScript front end states of the run's report beside its graph
 * (contract/grammar/graph.md "Report"): one `report` record per entry of a run section,
 * every path relative to the target root.
 */

import type { RunAnalysis } from "../analysis.ts";
import { displayName } from "../inventory.ts";
import type { kindOf } from "../config.ts";
import { dirnamePath, normalizePath, relativePath } from "../paths.ts";
import { positionKey, type Position } from "../position.ts";
import { heldFor } from "./matrix.ts";
import { bytewise } from "../text/compare.ts";
import { exemptionsOf } from "../exemptions/lifecycle.ts";
import type { RecordValue } from "./frame.ts";

/** What the report names the target by, which the analysis does not carry. */
export interface StatedTarget {
  readonly kind: ReturnType<typeof kindOf>;
  readonly identity: string;
  /** The target root, absolute. */
  readonly root: string;
  /** Whether the host asks for what each exemption rests on. */
  readonly evidence?: boolean;
}

type ReportRecord = { readonly type: string } & Record<string, RecordValue>;

/**
 * `path` relative to `root`, climbing out of it with `..` where it lies beside it: a
 * declared consumer's directory.
 */
function fromRoot(root: string, path: string): string {
  const at = normalizePath(root)
    .split("/")
    .filter((one) => one !== "");
  const to = normalizePath(path)
    .split("/")
    .filter((one) => one !== "");
  let shared = 0;
  while (shared < at.length && shared < to.length && at[shared] === to[shared]) {
    shared++;
  }
  const climbed = [...at.slice(shared).map(() => ".."), ...to.slice(shared)];
  return climbed.length === 0 ? "." : climbed.join("/");
}

/** A path as the report names it: below the root, or climbing out of it. */
function below(root: string, path: string): string {
  return relativePath(root, path) ?? fromRoot(root, path);
}

/** The notes the run states, each once, as the report schema spells them. */
function notes(analysis: RunAnalysis, root: string): ReportRecord[] {
  const { run } = analysis;
  const out: Record<string, RecordValue>[] = [];
  for (const entry of run.unmappedEntries) {
    out.push({
      kind: "unmapped-entry",
      path: relativePath(root, entry.dir) ?? ".",
      key: "ts.entry_files",
      message: `the manifest's ${entry.member} names ${below(root, entry.path)}, which reads back to no source file of the target: name the file it is built from in ts.entry_files`,
    });
  }
  const sites = new Set<string>();
  for (const load of run.unseenLoads) {
    const { path, line, column } = load.position;
    const site = `${path}:${String(line)}:${String(column)}`;
    if (!sites.has(site)) {
      sites.add(site);
      out.push({
        kind: "computed-load",
        path: dirnamePath(path),
        message: `${site} loads a module by a computed path the analysis cannot resolve, so the configurations compiling it report what no root reaches at probable at most, whatever ts.roots_complete says`,
      });
    }
  }
  for (const { specifier, position } of run.unresolvedSpecifiers) {
    out.push({
      kind: "unresolved-specifier",
      path: dirnamePath(position.path),
      message: `${position.path}:${String(position.line)}:${String(position.column)} loads ${JSON.stringify(specifier)}, which resolves to no file, so it references nothing`,
    });
  }
  const files = new Map<string, Set<string>>();
  const unwritten = new Set<string>();
  for (const one of run.heldScripts) {
    files.set(one.dir, new Set([...(files.get(one.dir) ?? []), ...one.files]));
    if (one.unwritten) {
      unwritten.add(one.dir);
    }
  }
  for (const [dir, paths] of files) {
    const lines = [
      ...(paths.size === 0
        ? []
        : [
            `commands the analysis does not read name ${[...paths].sort(bytewise).join(", ")}, so no finding is reported about ${paths.size === 1 ? "that file itself or the names it exports" : "those files themselves or the names they export"}`,
          ]),
      ...(unwritten.has(dir)
        ? [
            "a command runs a file whose path no word of it writes, so a finding that a file of the package is never built or never imported is possible at most",
          ]
        : []),
    ];
    out.push({
      kind: "unread-command",
      path: relativePath(root, dir) ?? ".",
      message: lines.join("; "),
    });
  }
  const unique = new Map(out.map((one) => [JSON.stringify(one), one] as const));
  return [...unique.values()].map((note) => ({ type: "report", note }));
}

/**
 * Per configuration in which the analysis left a question open, how many and how many
 * declarations an answer could keep live: a manifest it cannot read, a package whose command
 * strings may name a file, and each place a name may stand for whatever bears it.
 */
function unanswered(analysis: RunAnalysis): ReportRecord[] {
  const live = analysis.input.run.held;
  const { run } = analysis;
  return run.projects.flatMap((project) => {
    const configured = analysis.configured.find((one) =>
      one.configurations.some(({ id }) => id === project.id),
    );
    const held = (path: string): boolean =>
      configured !== undefined && heldFor(configured, path).includes(project.id);
    const spelled = new Set(
      (configured?.references ?? [])
        .filter((one) => one.guessed === true && held(one.position.path))
        .map((one) => positionKey(one.position)),
    );
    const questions =
      spelled.size +
      run.unread.filter((one) => one.kind === "manifest" && one.configFile === project.configFile)
        .length +
      run.heldScripts.filter((one) => one.configFile === project.configFile && one.files.length > 0)
        .length;
    if (questions === 0) {
      return [];
    }
    const declarations = new Set(
      (configured?.symbols ?? [])
        .filter((one) => live.has(one.id) && held(one.position.path))
        .map((one) => one.id),
    );
    return [
      {
        type: "report",
        unanswered_question: {
          configuration: project.id,
          questions,
          declarations: declarations.size,
        },
      },
    ];
  });
}

/** What each exemption of the run rests on, and what it does with its declaration. */
function evidence({ input }: RunAnalysis): ReportRecord[] {
  const { matrix, stated } = input.run;
  const declared = new Map(matrix.union.symbols.map((symbol) => [symbol.id, symbol]));
  const place = ({ path, line, column }: Position): RecordValue => ({ path, line, column });
  return (["kept", "tested", "withheld"] as const).flatMap((as) =>
    exemptionsOf(stated[as]).flatMap((record) => {
      const symbol = declared.get(record.id);
      const holder = record.whileLive === undefined ? undefined : declared.get(record.whileLive);
      return symbol === undefined
        ? []
        : [
            {
              type: "report",
              evidence: {
                ref: symbol.ref,
                kind: symbol.kind,
                class: record.class,
                detail: record.detail,
                at: place(symbol.position),
                site: place(record.site),
                as,
                ...(holder === undefined ? {} : { while: [holder.ref] }),
              },
            },
          ];
    }),
  );
}

/** Every `report` record of the run, in the order the report's sections are. */
export function reportRecords(analysis: RunAnalysis, target: StatedTarget): ReportRecord[] {
  const { run } = analysis;
  const root = target.root;
  const skips = new Map(
    run.typeErrorSkips.map((one) => {
      const skip = { path: one.path, line: one.line, message: one.message };
      return [JSON.stringify(skip), skip] as const;
    }),
  );
  return [
    { type: "report", target: { kind: target.kind, identity: target.identity } },
    ...run.projects.map((one) => ({
      type: "report",
      configuration: { id: one.id, project: below(root, one.configFile) },
    })),
    ...run.notBuilt.map((one) => ({
      type: "report",
      configuration_not_built: {
        id: one.id,
        project: below(root, one.configFile),
        error: one.error,
      },
    })),
    ...run.consumers.map((one) => ({
      type: "report",
      consumer_loaded: { id: one.id, role: "consumer", path: fromRoot(root, one.path) },
    })),
    ...run.testFileRules.map((one) => ({
      type: "report",
      test_file_rule: { rule: one.rule, matched: one.matched },
    })),
    ...[...skips.values()].map((skip) => ({ type: "report", type_error_skip: skip })),
    ...notes(analysis, root),
    ...unanswered(analysis),
    ...run.conventionsApplied.map((one) => ({
      type: "report",
      convention_applied: {
        name: one.name,
        package: one.package,
        version: one.version,
        manifest: one.manifest,
      },
    })),
    ...run.unmatchedDeclarations.map((one) => ({
      type: "report",
      unmatched_declaration: { ref: one.ref, name: displayName(one.ref), key: one.key },
    })),
    ...(target.evidence === true ? evidence(analysis) : []),
  ];
}
