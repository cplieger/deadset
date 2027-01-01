import type { SourceFile } from "@typescript/native/ast";
import { conventionFailuresFor } from "../entries/conventions.ts";
import type { Host } from "../host.ts";
import { relativePath, resolvePath } from "../paths.ts";
import { diagnosticsOf, ownedAs, type Engine, type ProjectView, type Within } from "../session.ts";
import { skipAt, type Skip } from "../type-errors.ts";
import {
  classOf,
  lacksBasicType,
  projectErrors,
  renderDiagnostic,
  type LocatedDiagnostic,
} from "./diagnostics.ts";
import {
  targetRelative,
  unreadableDetail,
  type LoadedConsumer,
  type NotBuilt,
  type Origin,
} from "./discover.ts";
import { missingModule, pathsOf, type ModuleContext } from "./expected-module.ts";
import { FailureExit, failureLine, type Failure } from "../failure.ts";
import type { ProgramPlan, RunPlan } from "./plan.ts";
import { extentOf, type Extent } from "./joined.ts";
import { repeatedBy } from "./repeated.ts";
import { JAVASCRIPT_FILE } from "../javascript-file.ts";
import { readSpecifiers, type UnresolvedSpecifier } from "./specifiers.ts";
import { ownErrors } from "./workspace-run.ts";

/** What keeps one configuration from being analyzed. */
type Failed =
  /** Its project carries an error that leaves it unloaded, its configuration unreadable or not. */
  | {
      readonly kind: "load";
      readonly errors: readonly [LocatedDiagnostic, ...LocatedDiagnostic[]];
      readonly unreadable: boolean;
    }
  | {
      readonly kind: "setup";
      readonly failures: readonly [Failure, ...Failure[]];
      /** Whether it is a target's, whose files' references count where the configuration is dropped. */
      readonly target?: true;
    }
  /** The snapshot opened no project for it. */
  | { readonly kind: "unopened" };

/** What a failure ends or drops, by where the configuration comes from. */
const POLICY: Readonly<Record<Origin, Readonly<Record<Failed["kind"], "drop" | "end">>>> = {
  declared: { load: "end", setup: "end", unopened: "end" },
  scope: { load: "end", setup: "end", unopened: "end" },
  derived: { load: "drop", setup: "drop", unopened: "drop" },
  consumer: { load: "end", setup: "end", unopened: "end" },
};

/** One library or option an analyzed configuration names that the compiler does not have. */
export interface Unfound {
  readonly configFile: string;
  readonly what: "library" | "option";
  /** The compiler's error, rendered as a dropped configuration's is. */
  readonly error: string;
}

/** One target project the run analyzes, as classification leaves it. */
export interface Analyzed {
  readonly plan: ProgramPlan;
  /** Reads the project, its own files the target's. */
  readonly within: Within;
  readonly extent: Extent;
  /** Every type error of its own files, with the unit it skips. */
  readonly skips: readonly Skip[];
  /** Whether it holds one file only for the references that file makes. */
  readonly referenceOnly: (file: string) => boolean;
  /** The relative specifiers of its unchecked JavaScript files that resolve to no file. */
  readonly unresolved: readonly UnresolvedSpecifier[];
}

/** One consumer project the run reads the references of. */
interface Consumed {
  readonly within: Within;
  readonly consumer: LoadedConsumer;
}

/** Every opened project of a run that may be read, and what the run notes about the others. */
export interface Classified {
  readonly analyzed: readonly Analyzed[];
  /**
   * The projects read for what their files use alone, in configuration order: those a setup
   * failure dropped, and those of the loose files.
   */
  readonly unjudged: readonly Pick<Analyzed, "plan" | "within">[];
  readonly consumed: readonly Consumed[];
  /** The derived configurations dropped, discovery's first, then in configuration order. */
  readonly notBuilt: readonly NotBuilt[];
  readonly unfound: readonly Unfound[];
  /** The unresolved specifiers of every analyzed project, each once, in configuration order. */
  readonly unresolvedSpecifiers: readonly UnresolvedSpecifier[];
}

/**
 * The errors of one project's own files: an import of a module the project expects and
 * nothing provides is a setup failure, every other error a type error skipping its unit.
 * Where `plan`'s options do not check JavaScript, an unfound module of a JavaScript file is
 * none of them, a file `// @ts-check` checks included: {@link readSpecifiers} reads it.
 */
function readErrors<Brand>(
  project: ProjectView<Brand>,
  plan: ProgramPlan,
  errors: readonly LocatedDiagnostic[],
  context: ModuleContext,
): { readonly missing: readonly Failure[]; readonly skips: readonly Skip[] } {
  const files = new Map<string, SourceFile>(
    project.ownSourceFiles().map((file) => [file.fileName, file]),
  );
  const missing: Failure[] = [];
  const skips: Skip[] = [];
  for (const { diagnostic, at } of errors) {
    const file = diagnostic.fileName === undefined ? undefined : files.get(diagnostic.fileName);
    const kind = classOf(diagnostic, true);
    if (
      file === undefined ||
      kind === "ignored" ||
      ((kind === "module-not-found" || kind === "side-effect-module-not-found") &&
        !checksJavaScript(plan) &&
        JAVASCRIPT_FILE.test(file.fileName))
    ) {
      continue;
    }

    const line = at?.line ?? 1;
    const path = relativePath(context.targetRoot, file.fileName) ?? file.fileName;
    const expected =
      kind === "module-not-found" ? missingModule(context, file, diagnostic.pos) : undefined;
    if (expected !== undefined) {
      missing.push({
        failureClass: "missing-module",
        detail: `${path}:${String(line)}: ${path} imports ${JSON.stringify(expected.specifier)}, ${expected.reason}`,
      });
      continue;
    }
    const skip = skipAt(file, diagnostic.pos, line, diagnostic.text, context.targetRoot);
    if (skip !== undefined) {
      skips.push(skip);
    }
  }
  return { missing, skips };
}

function checksJavaScript(plan: ProgramPlan): boolean {
  return plan.options.checkJs === true;
}

function nonEmpty<T>(items: readonly T[]): readonly [T, ...T[]] | undefined {
  const [first, ...rest] = items;
  return first === undefined ? undefined : [first, ...rest];
}

/**
 * One target project with the target's files as its own: a file outside the target root that a
 * program reaches is none, so no position below the root names it, and neither is a file of an
 * installed package that the configuration names by its path.
 */
export function targetOwned<Brand>(
  { root, workspace }: RunPlan,
  view: ProjectView<Brand>,
): ProjectView<Brand> {
  return ownedAs(view, (file, external) => {
    const below = relativePath(root, file);
    return (
      below !== undefined &&
      !`/${below}`.includes("/node_modules/") &&
      (workspace === undefined ? !external : workspace.ownFile(file, external))
    );
  });
}

/** One target project read for what keeps it from being analyzed, or the skips it is analyzed with. */
function classifyTarget<Brand>(
  engine: Engine,
  host: Host,
  run: RunPlan,
  plan: ProgramPlan,
  project: ProjectView<Brand>,
  unfound: Unfound[],
): Failed | Omit<Analyzed, "plan" | "within"> {
  const { workspace, root } = run;
  const referenceOnly =
    workspace === undefined
      ? () => false
      : workspace.referenceOnly(plan.configFile, project.rootFiles);
  const unbuildable = workspace?.unbuildable(plan.configFile);
  if (unbuildable !== undefined) {
    return {
      kind: "setup",
      failures: [{ failureClass: "workspace-member-without-source", detail: unbuildable }],
      target: true,
    };
  }
  const raw = projectErrors(diagnosticsOf(project));
  const load = nonEmpty(raw.load);
  if (load !== undefined) {
    return { kind: "load", errors: load, unreadable: raw.unreadable };
  }
  const reading = readErrors(project, plan, ownErrors(raw.check, referenceOnly), {
    host,
    targetRoot: root,
    paths: pathsOf(plan.configFile, plan.parsed.options),
    member: (manifest) => workspace?.workspace.memberOf(manifest) !== undefined,
  });
  const specifiers = readSpecifiers(engine, host, project, {
    checked: checksJavaScript(plan),
    root,
    outputs: run.outputs,
  });
  const failures =
    nonEmpty(reading.missing) ??
    nonEmpty(specifiers.uninstalled === undefined ? [] : [specifiers.uninstalled]) ??
    nonEmpty(
      conventionFailuresFor(
        run.conventions,
        plan.configFile,
        project.ownSourceFiles().map((file) => file.fileName),
      ),
    );
  if (failures !== undefined) {
    return { kind: "setup", failures, target: true };
  }
  const display = (path: string): string => relativePath(root, path) ?? path;
  unfound.push(
    ...(["library", "option"] as const).flatMap((what) =>
      (what === "library" ? raw.unfound : raw.unknown).map((one) => ({
        configFile: plan.configFile,
        what,
        error: renderDiagnostic(one, display),
      })),
    ),
  );
  const missingGlobal = raw.unfound.find(({ diagnostic }) => lacksBasicType(diagnostic));
  // The checker types every value against nothing and places no error in a file, so every
  // file of the project is skipped whole.
  const skips =
    missingGlobal === undefined
      ? reading.skips
      : [
          ...reading.skips,
          ...project.ownSourceFiles().map((file) => ({
            record: {
              path: display(file.fileName),
              line: 1,
              message: missingGlobal.diagnostic.text,
            },
            file,
            unit: file,
          })),
        ];
  return {
    extent: extentOf(project),
    skips,
    referenceOnly,
    unresolved: specifiers.unresolved,
  };
}

/**
 * One consumer project read for what keeps its references from being read: a missing module, or
 * JavaScript whose imported dependencies are none of them installed, as a target's are. A workspace
 * declaration that cannot be read fails it where an import asks whether a package is a member.
 */
function classifyConsumer<Brand>(
  engine: Engine,
  host: Host,
  run: RunPlan,
  plan: ProgramPlan,
  consumer: LoadedConsumer,
  project: ProjectView<Brand>,
): Failed | Omit<Consumed, "within"> {
  const place = run.consumerWorkspaces.get(consumer.path);
  const consumerRoot = resolvePath(host.workingDirectory(), consumer.path);
  const raw = projectErrors(diagnosticsOf(project));
  const load = nonEmpty(raw.load);
  if (load !== undefined) {
    return { kind: "load", errors: load, unreadable: raw.unreadable };
  }
  let faulted: string | undefined;
  const reading = readErrors(project, plan, raw.check, {
    host,
    targetRoot: consumerRoot,
    paths: pathsOf(plan.configFile, plan.parsed.options),
    member: (manifest) => {
      if (place !== undefined && "fault" in place) {
        faulted = place.fault;
        return false;
      }
      return place?.workspace?.memberOf(manifest) !== undefined;
    },
  });
  const { uninstalled } = readSpecifiers(engine, host, project, {
    checked: checksJavaScript(plan),
    root: consumerRoot,
    outputs: run.outputs,
  });
  const details =
    faulted === undefined
      ? [...reading.missing, ...(uninstalled === undefined ? [] : [uninstalled])].map(
          (one) =>
            `the consumer ${consumer.path} does not build, its dependencies not installed: ${one.detail}`,
        )
      : [
          `the consumer ${consumer.path} imports a dependency a package below it declares, and its workspace declaration cannot be read to tell whether that package is a member: ${faulted}`,
        ];
  const failures = nonEmpty(
    details.map((detail) => ({ failureClass: "missing-consumer" as const, detail })),
  );
  return failures === undefined ? { consumer } : { kind: "setup", failures };
}

/** The setup failure one failed configuration ends the run with, its located errors printed first. */
function ending(plan: ProgramPlan, failed: Failed, root: string): readonly Failure[] {
  if (failed.kind === "setup") {
    return failed.failures;
  }
  const what =
    failed.kind === "load"
      ? `the configuration ${relativePath(root, plan.configFile) ?? plan.configFile} does not load, its errors printed above`
      : `the compiler opened no project for ${plan.configFile}`;
  return plan.consumer === undefined
    ? [
        {
          failureClass:
            failed.kind === "load" && failed.unreadable ? "unreadable-configuration" : "no-program",
          detail: `${what}: correct the configuration, or name the configurations to analyze`,
        },
      ]
    : [
        {
          failureClass: "missing-consumer",
          detail: `${what}, for the consumer ${plan.consumer.path}: check the consumer out at ${plan.consumer.path} and install its dependencies`,
        },
      ];
}

/** The setup failures a dropped derived configuration counts as, where it counts as any. */
function droppedFailures(
  failed: Failed,
  plan: ProgramPlan,
  root: string,
): { readonly failures?: readonly [Failure, ...Failure[]] } {
  if (failed.kind === "setup") {
    return { failures: failed.failures };
  }
  return failed.kind === "load" && failed.unreadable
    ? {
        failures: [
          {
            failureClass: "unreadable-configuration",
            detail: unreadableDetail(
              plan.id,
              `cannot be read as a compiler configuration: ${droppedBy(failed, root)}`,
            ),
          },
        ],
      }
    : {};
}

/** The first line of the error that drops one derived configuration. */
function droppedBy(failed: Failed, root: string): string {
  return failed.kind === "load"
    ? targetRelative(
        renderDiagnostic(failed.errors[0], (path) => relativePath(root, path) ?? path),
        root,
      )
    : failed.kind === "setup"
      ? targetRelative(failureLine(failed.failures[0]), root)
      : "the compiler opened no project for the configuration";
}

/**
 * Every opened project of the run classified as analyzed, dropped or failing by the policy
 * table, before any stage reads one. A failure that ends the run is one {@link FailureExit}, by
 * this precedence: a configuration the snapshot opened nothing for, then the setup failures,
 * then the configurations that did not load with their errors, then, where every derived
 * configuration was dropped, their setup failures or the first reason.
 */
export function classify(
  engine: Engine,
  host: Host,
  run: RunPlan,
  opened: ReadonlySet<string>,
  apart: (configFile: string) => Within,
): Classified {
  const { root } = run;
  const notBuilt: NotBuilt[] = [...run.discovery.notBuilt];
  const unfound: Unfound[] = [];
  const analyzed: Analyzed[] = [];
  const unjudged: Pick<Analyzed, "plan" | "within">[] = [];
  const consumed: Consumed[] = [];
  /** Reads a target's project, its own files the target's. */
  const owned =
    ({ configFile }: ProgramPlan): Within =>
    (use) =>
      apart(configFile)((view) => use(targetOwned(run, view)));
  const ended = new Map<Failed["kind"], { plan: ProgramPlan; failed: Failed }[]>();
  const [loose, judged] = [true, false].map((one) =>
    run.plans.filter((plan) => (plan.loose === true) === one),
  ) as [ProgramPlan[], ProgramPlan[]];
  const unopened = judged.filter((plan) => !opened.has(plan.configFile));
  const repeated = repeatedBy(judged);
  const answers = new Map<ProgramPlan, Failed | Analyzed | Consumed>();
  // A configuration that repeats another is read only where none of those it repeats is.
  for (const plan of [
    ...judged.filter((one) => !repeated.has(one)),
    ...judged.filter((one) => repeated.has(one)),
  ]) {
    const read = repeated.get(plan)?.some((one) => {
      const answer = answers.get(one);
      return answer !== undefined && !("kind" in answer);
    });
    if (opened.has(plan.configFile) && read !== true) {
      const { consumer } = plan;
      const within = consumer === undefined ? owned(plan) : apart(plan.configFile);
      const answer = within((project) =>
        consumer === undefined
          ? classifyTarget(engine, host, run, plan, project, unfound)
          : classifyConsumer(engine, host, run, plan, consumer, project),
      );
      answers.set(plan, "kind" in answer ? answer : { ...answer, plan, within });
    }
  }
  const outcomes = [
    ...judged.flatMap((plan) => {
      const outcome = answers.get(plan);
      return outcome === undefined ? [] : [{ plan, outcome }];
    }),
    ...unopened.map((plan) => ({ plan, outcome: { kind: "unopened" } as const })),
  ];
  for (const { plan, outcome } of outcomes) {
    if (!("kind" in outcome)) {
      if ("consumer" in outcome) {
        consumed.push(outcome);
      } else {
        analyzed.push(outcome);
      }
    } else if (POLICY[plan.origin][outcome.kind] === "end") {
      ended.set(outcome.kind, [...(ended.get(outcome.kind) ?? []), { plan, failed: outcome }]);
    } else {
      notBuilt.push({
        id: plan.id,
        configFile: plan.configFile,
        error: droppedBy(outcome, root),
        ...droppedFailures(outcome, plan, root),
      });
      if (outcome.kind === "setup" && outcome.target === true) {
        unjudged.push({ plan, within: owned(plan) });
      }
    }
  }
  for (const plan of loose) {
    if (opened.has(plan.configFile)) {
      unjudged.push({ plan, within: owned(plan) });
    }
  }
  for (const kind of ["unopened", "setup", "load"] as const) {
    const all = ended.get(kind) ?? [];
    const failures = nonEmpty(all.flatMap(({ plan, failed }) => ending(plan, failed, root)));
    if (failures !== undefined) {
      throw new FailureExit(
        kind === "unopened" ? [failures[0]] : failures,
        all.flatMap(({ failed }) => (failed.kind === "load" ? failed.errors : [])),
      );
    }
  }
  const setupDropped = nonEmpty(notBuilt.flatMap((one) => one.failures ?? []));
  const [first] = notBuilt;
  if (analyzed.length === 0 && first !== undefined) {
    throw new FailureExit(
      setupDropped ?? [
        {
          failureClass: "no-program",
          detail: `no configuration discovery derived could be built; ${first.id}: ${first.error}`,
        },
      ],
    );
  }
  const unresolvedSpecifiers = [
    ...new Map(
      analyzed
        .flatMap((one) => one.unresolved)
        .map((one) => {
          const { path, line, column } = one.position;
          return [JSON.stringify([path, line, column, one.specifier]), one] as const;
        }),
    ).values(),
  ];
  return { analyzed, unjudged, consumed, notBuilt, unfound, unresolvedSpecifiers };
}
