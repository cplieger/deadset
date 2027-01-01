/**
 * One run's passes, composed: the projects discovery names, opened in one snapshot of one
 * client, each read through the stages in dependency order, and the per-project answers
 * merged into the run's. The stages take a project's view, which only this composition
 * makes: a view carries a project's identity in its type so a handle cannot cross to
 * another project's checker, which holds only for views the session hands out.
 */

import { isStringLiteralLikeNode, type SourceFile } from "@typescript/native/ast";
import { lineOf, readComponent } from "./component-files.ts";
import { kindOf, type PartialConfig, type ResolvedConfig } from "./config.ts";
import { consumerReferences } from "./consumers.ts";
import {
  configuredDeclarations,
  configuredRef,
  declarationsNamed,
} from "./roots/configured-declarations.ts";
import { configurationNeeds, dependenciesOf, projectNeeds } from "./dependencies.ts";
import { carriersOf, NO_CARRIERS, type Carriers } from "./exposure.ts";
import { deprecatedDeclarations } from "./deprecation.ts";
import { moduleIdentity, type LoadedConsumer, type NotBuilt } from "./load/discover.ts";
import type { Unfound } from "./load/classify.ts";
import { builtKey } from "./load/joined.ts";
import { loadRun, type LoadedRun } from "./load/load.ts";
import type { AppliedConvention } from "./entries/conventions.ts";
import { readSources, type SourceFacts } from "./entries/sources.ts";
import { readWorkflows, type Workflows } from "./entries/workflow-steps.ts";
import { generatedFilesOf, type GeneratedFact } from "./exemptions/generated-file.ts";
import { expectedErrorLines } from "./findings/expected-errors.ts";
import { inOperandNames } from "./findings/in-operands.ts";
import { sourceFilesOf, type SourceFiles } from "./source-files.ts";
import { DETECTORS, detection } from "./exemptions/detectors.ts";
import { exemptionsOf, settle, type Detectors, type Exemption } from "./exemptions/lifecycle.ts";
import { writtenRuns } from "./entries/written-runs.ts";
import { heldByInclusion, sourcePaths, sourceTree } from "./file-facts.ts";
import type { EmitterInput } from "./findings/emitter.ts";
import type { Host } from "./host.ts";
import { implementations, mergeImplementations } from "./findings/implementations.ts";
import { intraFunctionFacts, projectParts, type ProjectParts } from "./intra-function-parts.ts";
import { type Inventory } from "./inventory.ts";
import { inventory } from "./inventory/enumerate.ts";
import { readManifest, type ManifestEntry } from "./roots/manifest.ts";
import {
  heldFor,
  matrixOf,
  referenceKey,
  type Configured,
  type HeldFor,
  type Matrix,
} from "./graph/matrix.ts";
import { OUTSIDE, type Graph } from "./graph/union.ts";
import {
  ancestors,
  dirnamePath,
  extensionOf,
  joinPath,
  relativePath,
  resolvePath,
} from "./paths.ts";
import { isComponentFile, type Position } from "./position.ts";
import type { TypeErrorSkip } from "./type-errors.ts";
import { skippedUnits, type SkippedUnit } from "./type-errors.ts";
import { references, type Reference } from "./references.ts";
import { rootSet, runOnly, type Roots, type HeldScripts } from "./roots/root-set.ts";
import type { Scope } from "./scope.ts";
import { decodedMembers } from "./exemptions/decoded-members.ts";
import { outsideTestReferences, testFilesAt, type OutsideTest } from "./tests/outside.ts";
import type { UnseenLoad } from "./roots/unseen-loads.ts";
import type { UnresolvedSpecifier } from "./load/specifiers.ts";
import { formedForNode } from "./load/synthesize.ts";
import type { UnreadInput } from "./load/plan.ts";
import { GLOBALS_RUNNER, namesTestGlobals } from "./load/test-globals.ts";
import {
  targetTestFile,
  testFilePaths,
  testFileRulesOf,
  type TestFileRule,
} from "./tests/file-class.ts";
import { testSupportFiles, type TestEvidence } from "./tests/support.ts";
import type { Engine, ProjectView } from "./session.ts";
import { accessorsOf, storesOf } from "./stores.ts";
import {
  inlineDirectives,
  inlineSuppressions,
  type InlineDirective,
} from "./suppression/inline.ts";
import type { Suppressions } from "./suppression/records.ts";
import type { Mode } from "./tests/file-class.ts";
import { bytewise } from "./text/compare.ts";
import { holdsManifest, manifestAt } from "./fs/manifest.ts";
import { runDirectories } from "./entries/run-directories.ts";
import { globExpression } from "./text/glob.ts";

/** What every stage after the root set reads of one project. */
interface ProjectRead {
  /** The configurations the project is read for. */
  readonly configurations: readonly HeldFor[];
  readonly held: Inventory;
  readonly rooted: Roots;
  /**
   * The paths below the target root of the workspace-package files the project holds
   * only for the references they make.
   */
  readonly referenceOnly: readonly string[];
  /** Every type error of the project's own files that skipped a unit. */
  readonly typeErrorSkips: readonly TypeErrorSkip[];
  /** The lines each of those skips withholds every finding on. */
  readonly skipped: readonly SkippedUnit[];
  /** The project's generated files, by path below the target root, each with what decided it. */
  readonly generated: ReadonlyMap<string, GeneratedFact>;
  /** What the project's entry sources enter and name, read once. */
  readonly sources: SourceFacts;
  /** Whether the run formed the program to resolve its modules as Node does (program.36). */
  readonly formedForNode: boolean;
}

/** One target project the run analyzes, as its stage is handed it. */
interface OpenedProject {
  /** Enumerates and roots the project; called only inside the stage it was handed to. */
  readonly read: () => ProjectRead;
}

/**
 * What the files only a dropped configuration or no configuration at all holds use; the run
 * reports nothing about them.
 */
interface UnjudgedUses {
  /** Their references to declarations the run judges, each held by no declaration. */
  readonly references: readonly Reference[];
  /** The exemption records some of those references stand for, a test file's apart. */
  readonly stated: Readonly<Record<"kept" | "tested", readonly Exemption[]>>;
  readonly testFiles: readonly string[];
  readonly imports: ReadonlyMap<string, readonly string[]>;
  readonly needs: ReturnType<typeof projectNeeds>;
  readonly inOperands: readonly string[];
  /** The files a path one of them writes names. */
  readonly addressed: readonly string[];
}

/** What reading a loaded run's projects answered. */
interface ProjectsRead<Answer> {
  readonly answers: readonly Answer[];
  readonly unjudged: readonly UnjudgedUses[];
  /** Every reference a consumer makes to a declaration of the target, each once. */
  readonly references: readonly Reference[];
  /** The test files below the target root no project the run reads holds, parsed. */
  readonly outsideTests: readonly OutsideTest[];
  /** The target root's workflow steps, git hooks and makefile, read once for every project. */
  readonly workflows: Workflows;
}

/**
 * Reads every project the load phase analyzes through `stage`, which enumerates and roots one
 * if it reads it, and each declared consumer's project for its references to the target,
 * one after the other. A type error in an own file skips the unit holding it.
 */
function readProjects<Answer>(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: PartialConfig,
  stage: <Brand>(project: ProjectView<Brand>, opened: OpenedProject) => Answer,
  uses: <Brand>(
    project: ProjectView<Brand>,
    read: Pick<ProjectRead, "held" | "sources" | "formedForNode">,
    judges: (path: string) => boolean,
  ) => UnjudgedUses,
): LoadedRun<ProjectsRead<Answer>> {
  const targetRoot = scope.target.path;
  const absoluteRoot = resolvePath(host.workingDirectory(), targetRoot);
  const testPatterns = config.ts.test_files.map(globExpression);
  const parse = (fileName: string, text: string) => engine.parseSourceFile(fileName, text);
  return loadRun(engine, host, scope, config, ({ plan, classified, readings, runFiles }) => {
    const { packages, conventions } = plan;
    const workflows = readWorkflows(host, targetRoot);
    const options = {
      host,
      manifest: packages.manifest,
      otherPackages: packages.entries,
      entryFiles: config.ts.entry_files,
      parse,
      publishedAPI: config.target.kind !== undefined && kindOf(config.target.kind) === "library",
      publishedMembers: packages.published,
      runFiles,
    };
    const heldFiles = new Set<string>();
    const entryPatterns = config.ts.entry_files.map(globExpression);
    const sourcesOf = (files: SourceFiles): SourceFacts =>
      readSources({
        host,
        targetRoot,
        files,
        parse,
        testFiles: config.ts.test_files,
        named: new Set([
          ...[...files.byPath].flatMap(([path, file]) =>
            entryPatterns.some((pattern) => pattern.test(path)) ? [file.fileName] : [],
          ),
          ...[...packages.manifest.entries, ...packages.entries].flatMap((entry) =>
            entry.role === "script" ? [] : files.named(entry.path).map((file) => file.fileName),
          ),
        ]),
        conventions,
        workflows,
      });
    const answers = readings.map(({ members, within, joined }) =>
      within((opened) => {
        const project: typeof opened = joined === undefined ? opened : { ...opened, joined };
        const skips = [
          ...new Map(
            members
              .flatMap((one) => one.skips)
              .map(
                (one) => [JSON.stringify([one.record, one.unit.pos, one.unit.end]), one] as const,
              ),
          ).values(),
        ];
        const referenceOnly = (file: string): boolean =>
          members.every((one) => !one.extent.own.has(file) || one.referenceOnly(file));
        const read = (): ProjectRead => {
          const held = inventory(project, host, targetRoot);
          const own = sourceFilesOf(project, targetRoot);
          const sources = sourcesOf(own);
          const rooted = rootSet(project, held, targetRoot, { ...options, sources, skips });
          const generated = generatedFilesOf(own, sources.generated);
          return {
            configurations: members.map((one) => ({
              id: one.plan.id,
              configFile: one.plan.configFile,
              ...(members.length === 1
                ? {}
                : {
                    paths: new Set(
                      [...one.extent.own].flatMap((file) => relativePath(absoluteRoot, file) ?? []),
                    ),
                  }),
            })),
            held,
            rooted,
            typeErrorSkips: skips.map((one) => one.record),
            skipped: skippedUnits(skips, absoluteRoot),
            referenceOnly: project
              .ownSourceFiles()
              .filter((file) => referenceOnly(file.fileName))
              .flatMap((file) => relativePath(absoluteRoot, file.fileName) ?? []),
            generated,
            sources,
            formedForNode: formedForNode(members[0].plan),
          };
        };
        for (const file of project.ownSourceFiles()) {
          heldFiles.add(relativePath(absoluteRoot, file.fileName) ?? file.fileName);
        }
        return stage(project, { read });
      }),
    );
    const judged = new Set(heldFiles);
    const readUnder = new Map<string, ReadonlySet<string>>();
    const unjudged = classified.unjudged.flatMap(({ plan: planned, within }) =>
      within((project): UnjudgedUses[] => {
        const files = project
          .ownSourceFiles()
          .map((file) => relativePath(absoluteRoot, file.fileName) ?? file.fileName);
        files.forEach((path) => heldFiles.add(path));
        const key = builtKey(planned);
        const before = readUnder.get(key) ?? new Set();
        // What its files use was read where a built configuration, or one before it, holds them.
        if (files.every((path) => judged.has(path) || before.has(path))) {
          return [];
        }
        readUnder.set(key, before.union(new Set(files)));
        const read = {
          held: inventory(project, host, targetRoot),
          sources: sourcesOf(sourceFilesOf(project, targetRoot)),
          formedForNode: formedForNode(planned),
        };
        return [uses(project, read, (path) => judged.has(path))];
      }),
    );
    const consumed = new Map<string, Reference>();
    for (const { within, consumer } of classified.consumed) {
      const side = { id: consumer.id, root: consumer.path };
      const read = within((project) =>
        consumerReferences(project, host, targetRoot, side, config, parse),
      );
      for (const reference of read.references) {
        consumed.set(referenceKey(reference), reference);
      }
    }
    const outsideTests = testFilesAt(
      host,
      targetRoot,
      sourcePaths(host, targetRoot).filter(
        (path) => !heldFiles.has(path) && testPatterns.some((pattern) => pattern.test(path)),
      ),
      parse,
    );
    return {
      answers,
      unjudged,
      references: [...consumed.values()],
      outsideTests,
      workflows,
    };
  });
}

/** The production mode a configuration sets: a consumer's test reference is classed as `analysis.consumer_tests` says. */
export function productionMode(config: PartialConfig): Mode {
  return {
    production: true,
    consumerTestsProduction: config.analysis.consumer_tests === "production",
  };
}

/** The run's merged reference graph, beside the records the graph transfer restates as roots, marks and questions. */
export interface RunGraph {
  readonly matrix: Matrix;
  /** Every exemption record the detectors found, each once. */
  readonly exempt: readonly Exemption[];
  /** The records as their evidence is stated, by what each does, one for each place found. */
  readonly stated: Readonly<Record<"kept" | "tested" | "withheld", readonly Exemption[]>>;
  /** The declarations of the run whose use the analysis cannot tell, each once. */
  readonly uncertain: readonly string[];
  /** Each of {@link uncertain}, both ends of a guessed reference, and all those reach. */
  readonly held: ReadonlySet<string>;
  readonly mode: Mode;
  /** The data members the open retention holds back, whose own findings the transfer withholds. */
  readonly opened: ReadonlySet<string>;
  /** The component files the run holds, by path below the target root. */
  readonly componentFiles: ReadonlySet<string>;
  /** The lines of the units type errors skipped, on which the run reports nothing. */
  readonly skipped: readonly SkippedUnit[];
}

/** One `<script` start tag of a component file the run read no block for. */
interface ComponentWarning {
  /** The file, below the target root. */
  readonly path: string;
  readonly line: number;
  readonly reason: string;
}

/** What the sweep of one run reads of each project, beside what a caller's stage adds. */
interface SweptProject<Extra> {
  readonly configured: Configured;
  readonly exempt: readonly Exemption[];
  readonly tested: readonly Exemption[];
  /**
   * The open retention's records, one per data member, which hold nothing live: the
   * findings stage withholds each member's own finding.
   */
  readonly opened: readonly Exemption[];
  /** The conversion methods a value of whose type goes where nobody can tell who converts it. */
  readonly erased: readonly string[];
  /**
   * The declarations of the project whose use the analysis cannot tell: what a command string
   * may name, an entry of a CommonJS export table, and what a guessed reference names.
   */
  readonly uncertain: readonly string[];
  /** The data members a generic declared outside the analysis fills, which it may read. */
  readonly filledOutside: readonly string[];
  /** What only a bundler's retry of an import Node leaves unresolved names (program.38). */
  readonly possiblyLoaded: readonly string[];
  readonly addressed: readonly string[];
  readonly typeErrorSkips: readonly TypeErrorSkip[];
  readonly skipped: readonly SkippedUnit[];
  /** The component files the project holds of its own, by path below the target root. */
  readonly componentFiles: readonly string[];
  readonly componentWarnings: readonly ComponentWarning[];
  /** The manifest entries the project reads back to no file of its own. */
  readonly unmappedEntries: readonly ManifestEntry[];
  readonly heldScripts: readonly HeldScripts[];
  readonly extra: Extra;
}

/** What one project's stage reads while its view is open, before the run's test-support code is known. */
interface ReadProject<Extra> {
  readonly projectRead: ProjectRead;
  readonly references: readonly Reference[];
  readonly possiblyLoaded: readonly string[];
  readonly addressed: readonly string[];
  readonly testFiles: readonly string[];
  readonly evidence: readonly Exemption[];
  readonly componentFiles: readonly string[];
  readonly componentWarnings: readonly ComponentWarning[];
  /** Per own file below the target root, the module specifiers its imports write. */
  readonly imports: ReadonlyMap<string, readonly string[]>;
  /** The data members its production code decodes into. */
  readonly filledOutside: readonly string[];
  readonly extra: Extra;
}

/** What a run read of its projects before any sweep: the matrix, its exemptions, and each project's answers. */
interface ReadRun<Extra> {
  readonly matrix: Matrix;
  readonly exempt: readonly Exemption[];
  readonly tested: readonly Exemption[];
  /** Every project's open retention records. */
  readonly opened: readonly Exemption[];
  /** The declarations of the run whose use the analysis cannot tell, each once. */
  readonly uncertain: readonly string[];
  readonly projects: readonly SweptProject<Extra>[];
  /** Every declared consumer, each loaded, in the scope's order. */
  readonly consumers: readonly LoadedConsumer[];
  /** Whether the scope declares a consumer, loaded or not. */
  readonly declaresConsumers: boolean;
  /** What the files of the dropped configurations the compiler opened, and the loose ones, use. */
  readonly unjudged: readonly UnjudgedUses[];
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Per configuration whose component files the run cannot read, the reason. */
  readonly componentsUnread: readonly ComponentsUnread[];
  /** Per analyzed configuration, each library or option it names that the compiler does not have. */
  readonly unfound: readonly Unfound[];
  /** The relative specifiers of the run's unchecked JavaScript files that resolve to no file. */
  readonly unresolvedSpecifiers: readonly UnresolvedSpecifier[];
  /** The inputs the run could not read. */
  readonly unread: readonly UnreadInput[];
  /** The convention rows the run applied. */
  readonly conventionsApplied: readonly AppliedConvention[];
  /** The dependencies the applied rows' short names use. */
  readonly conventionUses: readonly string[];
  /** The directory of every workspace member, absolute. */
  readonly memberDirs: readonly string[];
  /** The directory of every nested package, absolute. */
  readonly nestedDirs: readonly string[];
  /** The target root's workflow steps, git hooks and makefile, read once. */
  readonly workflows: Workflows;
}

/** The manifest section of a package test evidence counts, and the sections that keep one out of it. */
const DEV_SECTION = "devDependencies";
const OTHER_SECTIONS = ["dependencies", "peerDependencies", "optionalDependencies"] as const;

/**
 * The imports of a run's own files and the manifests below the target root that test
 * evidence reads: a package is a devDependency of a file where the nearest manifest at or
 * above it that declares the package declares it under `devDependencies` alone.
 */
function testEvidence(
  host: Host,
  targetRoot: string,
  projects: readonly { readonly imports: ReadonlyMap<string, readonly string[]> }[],
): TestEvidence {
  const imports = new Map<string, readonly string[]>();
  for (const one of projects) {
    for (const [path, specifiers] of one.imports) {
      imports.set(path, specifiers);
    }
  }
  const manifests = new Map<string, Readonly<Record<string, unknown>> | undefined>();
  const manifestIn = (dir: string): Readonly<Record<string, unknown>> | undefined => {
    if (!manifests.has(dir)) {
      manifests.set(dir, manifestAt(host, dir));
    }
    return manifests.get(dir);
  };
  const declares = (section: unknown, name: string): boolean =>
    typeof section === "object" && section !== null && Object.hasOwn(section, name);
  const root = resolvePath(host.workingDirectory(), targetRoot);
  return {
    imports,
    devDependency: (path, name) => {
      for (const dir of ancestors(dirnamePath(joinPath(root, path)), root)) {
        const manifest = manifestIn(dir);
        const other = OTHER_SECTIONS.some((one) => declares(manifest?.[one], name));
        if (declares(manifest?.[DEV_SECTION], name) || other) {
          return !other;
        }
      }
      return false;
    },
  };
}

/** The specifiers each of a project's own files imports, by its path below the target root. */
function importsOf<Brand>(
  project: ProjectView<Brand>,
  targetRoot: string,
): ReadonlyMap<string, readonly string[]> {
  const injected = project.program
    .getSourceFileNames()
    .some((name) => name.endsWith(`/node_modules/${GLOBALS_RUNNER}/globals.d.ts`));
  return new Map(
    project.ownSourceFiles().flatMap((file) => {
      const path = relativePath(targetRoot, file.fileName);
      if (path === undefined) {
        return [];
      }
      const specifiers = file.imports.filter(isStringLiteralLikeNode).map((one) => one.text);
      // A file calling the globals a program declares is written for their runner.
      return [
        [
          path,
          injected && namesTestGlobals(project, file)
            ? [...specifiers, GLOBALS_RUNNER]
            : specifiers,
        ],
      ];
    }),
  );
}

/**
 * Reads every project of the run, its references and exemptions, and `extra`'s answer,
 * while the project's view is open, and merges the projects into one matrix in the run's
 * order. Every configuration holds every consumer's references beside its own, because a
 * consumer calls the target whichever configuration the target is built under.
 */
function readRun<Extra>(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  mode: Mode,
  detectors: Detectors,
  extra: <Brand>(
    project: ProjectView<Brand>,
    read: ProjectRead,
    references: readonly Reference[],
    testFiles: readonly string[],
    unseenLoads: readonly UnseenLoad[],
  ) => Extra,
): ReadRun<Extra> {
  const targetRoot = scope.target.path;
  const consumers = scope.consumers.map((consumer) => consumer.path);
  const detect = detection(host, targetRoot, config, consumers, detectors);
  const directories = runDirectories(host, targetRoot, (fileName, text) =>
    engine.parseSourceFile(fileName, text),
  );
  const stage = <Brand>(project: ProjectView<Brand>, opened: OpenedProject): ReadProject<Extra> => {
    const projectRead = opened.read();
    const testFile = targetTestFile(projectRead.sources.testFiles);
    const resolved = references(project, projectRead.held, targetRoot, {
      testFile,
      directories,
      formedForNode: projectRead.formedForNode,
    });
    const testFiles = testFilePaths(project, targetRoot, testFile);
    const evidence = detect({
      project,
      held: projectRead.held,
      references: resolved.references,
      spoken: resolved.spoken,
      roots: new Set(
        projectRead.rooted.liveUnderReachability
          .filter((root) => !runOnly(root.kind))
          .map((root) => root.id),
      ),
      generated: projectRead.generated,
    });
    const components = project.ownSourceFiles().filter(isComponentFile);
    const pathOf = (file: (typeof components)[number]): string =>
      relativePath(targetRoot, file.fileName) ?? file.fileName;
    return {
      projectRead,
      references: resolved.references,
      possiblyLoaded: resolved.possiblyLoaded,
      addressed: resolved.addressed,
      testFiles,
      evidence,
      componentFiles: components.map(pathOf),
      imports: importsOf(project, targetRoot),
      componentWarnings: components.flatMap((file) =>
        readComponent(file.originalText, extensionOf(file.fileName)).warnings.map((warning) => ({
          path: pathOf(file),
          line: lineOf(file.originalText, warning.offset),
          reason: warning.reason,
        })),
      ),
      // Who fills a data member matters only where no record of the open retention withholds
      // what is found of the member.
      filledOutside: evidence.every((one) => one.open === undefined)
        ? decodedMembers(
            project,
            projectRead.held,
            productionFiles(project, targetRoot, testFiles),
            consumers,
          )
        : [],
      extra: extra(
        project,
        projectRead,
        resolved.references,
        testFiles,
        resolved.unseenLoads.flatMap((position) =>
          heldFor(projectRead, position.path).map((configuration) => ({ configuration, position })),
        ),
      ),
    };
  };
  const uses = <Brand>(
    project: ProjectView<Brand>,
    { held, sources, formedForNode }: Pick<ProjectRead, "held" | "sources" | "formedForNode">,
    judges: (path: string) => boolean,
  ): UnjudgedUses => {
    const testFile = targetTestFile(sources.testFiles);
    const testFiles = testFilePaths(project, targetRoot, testFile);
    const tests = new Set(testFiles);
    const paths = new Map(held.symbols.map((symbol) => [symbol.id, symbol.position.path]));
    // A file a built configuration holds too makes its references there.
    const counts = (at: Position, to: string): boolean =>
      !judges(at.path) && judges(paths.get(to) ?? to.replace(/:1:1$/u, ""));
    const made = references(project, held, targetRoot, { testFile, directories, formedForNode });
    const exempt = detect({
      project,
      held,
      references: made.references,
      spoken: made.spoken,
      roots: new Set(),
      generated: new Map(),
    }).filter(
      (one) => one.open === undefined && one.erased === undefined && counts(one.site, one.id),
    );
    return {
      references: [
        ...made.references
          .filter((one) => counts(one.position, one.to))
          .map((one): Reference => ({ ...one, unheld: true })),
        ...exempt.map((one): Reference => ({
          from: `${one.site.path}#`,
          to: one.id,
          position: one.site,
          use: "read",
          resolution: "syntax",
          test: tests.has(one.site.path),
          unheld: true,
        })),
      ],
      stated: {
        kept: exempt.filter((one) => !tests.has(one.site.path)),
        tested: exempt.filter((one) => tests.has(one.site.path)),
      },
      testFiles,
      imports: importsOf(project, targetRoot),
      needs: needsOf(engine, host, targetRoot, project, held, sources),
      inOperands: inOperandNames(project, targetRoot, testFiles),
      addressed: made.addressed,
    };
  };
  const read = readProjects<ReadProject<Extra>>(engine, host, scope, config, stage, uses);
  const unjudgedUses = read.result.unjudged;
  const outsidePaths = read.result.outsideTests.map((one) => one.path);
  const withOutside = read.result.answers.map((one) => ({
    ...one,
    references: [
      ...one.references,
      ...outsideTestReferences(read.result.outsideTests, one.projectRead.held, targetRoot),
      ...unjudgedUses.flatMap((one) => one.references),
    ],
    testFiles: [...one.testFiles, ...outsidePaths, ...unjudgedUses.flatMap((one) => one.testFiles)],
  }));
  // Test-support code is code only test code imports in any configuration of the run: a
  // configuration that holds no test file says nothing about what the tests import.
  const { support, testUsed } = testSupportFiles(
    withOutside.flatMap((one) => one.projectRead.held.symbols),
    withOutside.flatMap((one) => one.references),
    // An outside declaration naming a global augmentation calls nothing of its file.
    withOutside.flatMap((one) =>
      one.projectRead.rooted.liveUnderReachability.filter(
        (root) => root.kind !== "global-augmentation",
      ),
    ),
    withOutside.flatMap((one) => one.testFiles),
    testEvidence(host, targetRoot, [...withOutside, ...unjudgedUses]),
  );
  const settled = settle(
    withOutside.map((one) => ({
      records: one.evidence.filter((record) => record.open === undefined),
      held: one.projectRead.held,
      testFiles: new Set(one.testFiles),
      support,
    })),
    {
      references: [...withOutside.flatMap((one) => one.references), ...read.result.references],
      mode,
    },
  );
  const answers = withOutside.map((one, index): SweptProject<Extra> => {
    const { projectRead } = one;
    const records = settled[index]?.records ?? [];
    const made = [...one.references, ...(settled[index]?.references ?? [])];
    const held = new Set(projectRead.held.symbols.map((symbol) => symbol.position.path));
    const supportFiles = [...support].filter((path) => held.has(path)).sort(bytewise);
    const testUsedFiles = [...testUsed].filter((path) => held.has(path)).sort(bytewise);
    const configured: Configured = {
      configurations: projectRead.configurations,
      symbols: projectRead.held.symbols,
      references: made,
      roots: projectRead.rooted.liveUnderReachability,
      ...(projectRead.rooted.reachedByTests.length === 0
        ? {}
        : { testRoots: projectRead.rooted.reachedByTests }),
      testFiles: [...one.testFiles, ...supportFiles],
      ...(supportFiles.length === 0 ? {} : { supportFiles }),
      ...(testUsedFiles.length === 0 ? {} : { testUsedFiles }),
      ...(projectRead.held.ambient.size === 0 ? {} : { ambient: projectRead.held.ambient }),
      ...(projectRead.referenceOnly.length === 0
        ? {}
        : { referenceOnly: projectRead.referenceOnly }),
      ...(projectRead.held.dependents.size === 0
        ? {}
        : { dependents: projectRead.held.dependents }),
    };
    return {
      configured,
      exempt: records.filter((record) => record.erased === undefined),
      tested: settled[index]?.tested ?? [],
      opened: one.evidence.filter((record) => record.open !== undefined),
      erased: records.flatMap((record) => (record.erased === undefined ? [] : [record.id])),
      uncertain: [
        ...projectRead.held.tableHeld,
        ...projectRead.rooted.commandHeld,
        ...made.filter((reference) => reference.guessed === true).map((reference) => reference.to),
      ],
      filledOutside: one.filledOutside,
      possiblyLoaded: one.possiblyLoaded,
      addressed: one.addressed,
      typeErrorSkips: projectRead.typeErrorSkips,
      unmappedEntries: projectRead.rooted.unmappedEntries,
      heldScripts: projectRead.rooted.heldScripts,
      skipped: projectRead.skipped,
      componentFiles: one.componentFiles,
      componentWarnings: one.componentWarnings,
      extra: one.extra,
    };
  });
  const consumed = read.result.references;
  const projects = answers.map((one) =>
    consumed.length === 0
      ? one
      : {
          ...one,
          configured: {
            ...one.configured,
            references: [...one.configured.references, ...consumed],
          },
        },
  );
  return {
    matrix: matrixOf(projects.map((one) => one.configured)),
    exempt: exemptionsOf(projects.flatMap((one) => one.exempt)),
    tested: projects.flatMap((one) => one.tested),
    opened: projects.flatMap((one) => one.opened),
    uncertain: [
      ...new Set([
        ...answers.flatMap((one) => one.uncertain),
        ...consumed.filter((one) => one.guessed === true).map((one) => one.to),
      ]),
    ],
    projects,
    consumers: read.plan.discovery.consumers,
    declaresConsumers: scope.consumers.length > 0,
    unjudged: unjudgedUses,
    notBuilt: read.classified.notBuilt,
    componentsUnread: read.plan.workspace?.componentsUnread ?? [],
    unfound: read.classified.unfound,
    unresolvedSpecifiers: read.classified.unresolvedSpecifiers,
    unread: read.plan.unread,
    conventionsApplied: read.plan.conventions.applied,
    conventionUses: read.plan.conventions.uses,
    memberDirs: read.plan.packages.members,
    nestedDirs: read.plan.packages.nested,
    workflows: read.result.workflows,
  };
}

/** The merged reference graph of a read run, with the records the transfer sends beside it. */
function runGraphOf<Extra>(read: ReadRun<Extra>, mode: Mode): RunGraph {
  const graph = read.matrix.union;
  const anyUse = graph.references.filter((one) => one.anyUse === true).map((one) => one.to);
  const uncertain = [
    ...new Set([...read.uncertain, ...(anyUse.length === 0 ? [] : reached(graph, anyUse, true))]),
  ];
  const guessed = graph.references.flatMap((one) =>
    one.guessed === true ? [one.from, one.to] : [],
  );
  return {
    matrix: read.matrix,
    exempt: read.exempt,
    stated: {
      kept: [...read.exempt, ...read.unjudged.flatMap((one) => one.stated.kept)],
      tested: [...read.tested, ...read.unjudged.flatMap((one) => one.stated.tested)],
      withheld: read.opened,
    },
    uncertain,
    held: new Set(reached(graph, [...uncertain, ...guessed], false)),
    mode,
    opened: new Set(read.opened.map((record) => record.id)),
    componentFiles: new Set(read.projects.flatMap((one) => one.componentFiles)),
    skipped: read.projects.flatMap((one) => one.skipped),
  };
}

/** What each project contributes to the facts the graph transfer reads beside the graph. */
interface EmitterExtra {
  readonly deprecated: readonly string[];
  readonly accessors: ReturnType<typeof accessorsOf>;
  readonly needs: ReturnType<typeof projectNeeds>;
  readonly implementations: ReturnType<typeof implementations>;
  readonly heldByInclusion: readonly string[];
  readonly generated: ReadonlyMap<string, GeneratedFact>;
  readonly inOperands: readonly string[];
  readonly expectedErrors: readonly string[];
  readonly directives: readonly InlineDirective[];
  readonly declarationsNamed: readonly boolean[];
  readonly parts: ProjectParts;
  readonly unseenLoads: readonly UnseenLoad[];
  readonly carriers: Carriers;
}

/** The project's own files below the target root that are no test file. */
function productionFiles<Brand>(
  project: ProjectView<Brand>,
  targetRoot: string,
  testFiles: readonly string[],
): readonly SourceFile[] {
  const tests = new Set(testFiles);
  return [...sourceFilesOf(project, targetRoot).byPath].flatMap(([path, file]) =>
    tests.has(path) ? [] : [file],
  );
}

/** What one project needs from outside the target. */
function needsOf<Brand>(
  engine: Engine,
  host: Host,
  targetRoot: string,
  project: ProjectView<Brand>,
  held: Inventory,
  { configuration, workflows }: SourceFacts,
): ReturnType<typeof projectNeeds> {
  const parse = (fileName: string, text: string) => engine.parseSourceFile(fileName, text);
  return projectNeeds(project, held, host, targetRoot, parse, configuration, workflows);
}

/** Reads a run's projects with every per-project fact an emitter reads. */
export function readEmitterRun(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  mode: Mode,
  detectors: Detectors,
): ReadRun<EmitterExtra> {
  const targetRoot = scope.target.path;
  return readRun(
    engine,
    host,
    scope,
    config,
    mode,
    detectors,
    (project, read, references, testFiles, unseenLoads) => {
      const parts = projectParts(project, read.held, references, targetRoot);
      return {
        deprecated: deprecatedDeclarations(project, read.held),
        accessors: accessorsOf(project, read.held),
        needs: needsOf(engine, host, targetRoot, project, read.held, read.sources),
        implementations: implementations(project, read.held),
        heldByInclusion: heldByInclusion(project, targetRoot, read.generated),
        generated: read.generated,
        inOperands: inOperandNames(project, targetRoot, testFiles),
        expectedErrors: expectedErrorLines(project, targetRoot),
        directives: inlineDirectives(project, read.held, targetRoot, parts.imports).filter(
          (directive) => !read.referenceOnly.includes(directive.site.path),
        ),
        declarationsNamed: declarationsNamed(project, read.held, configuredDeclarations(config)),
        parts,
        unseenLoads,
        // Only a closed world reports an unnecessary export, which is all the carriers decide.
        carriers: config.consumers.complete ? carriersOf(project, read.held) : NO_CARRIERS,
      };
    },
  );
}

/**
 * The workspace members whose dependencies the run judges: `read` holds those a built
 * project holds a file below, `unbuilt` the others whose own directory, the nearest
 * manifest's above the configuration, holds a configuration the run could not build. A
 * member no configuration holds a file of is in neither. A nested package no built project
 * holds a file below joins `unbuilt` the same way.
 */
function judgedMembers(
  host: Host,
  targetRoot: string,
  read: ReadRun<EmitterExtra>,
): { readonly read: readonly string[]; readonly unbuilt: readonly string[] } {
  const root = resolvePath(host.workingDirectory(), targetRoot);
  const held = new Set(read.matrix.union.symbols.map((symbol) => symbol.position.path));
  const owners = new Set(
    read.notBuilt.map((one) => nearestManifestDir(host, root, one.configFile)),
  );
  const judged = { read: [] as string[], unbuilt: [] as string[] };
  for (const dir of read.memberDirs) {
    const below = relativePath(root, dir);
    if (below === undefined) {
      continue;
    }
    if ([...held].some((path) => path.startsWith(`${below}/`))) {
      judged.read.push(dir);
    } else if (owners.has(dir)) {
      judged.unbuilt.push(dir);
    }
  }
  for (const dir of read.nestedDirs) {
    const below = relativePath(root, dir);
    if (
      below !== undefined &&
      owners.has(dir) &&
      ![...held].some((path) => path.startsWith(`${below}/`))
    ) {
      judged.unbuilt.push(dir);
    }
  }
  return judged;
}

/** The files, by path, of each package one of whose entries reads back to no source. */
function unsourcedFiles(
  host: Host,
  targetRoot: string,
  read: ReadRun<EmitterExtra>,
): ReadonlySet<string> {
  const root = resolvePath(host.workingDirectory(), targetRoot);
  const dirs = new Set(
    unmappedEverywhere(read.projects).map((entry) =>
      resolvePath(host.workingDirectory(), entry.dir),
    ),
  );
  const files =
    dirs.size === 0 ? [] : read.matrix.union.symbols.filter((symbol) => symbol.kind === "file");
  return new Set(
    files
      .map((symbol) => symbol.position.path)
      .filter((path) => dirs.has(nearestManifestDir(host, root, joinPath(root, path)))),
  );
}

/** The directory of the nearest `package.json` at or above a file, inside `root`, else `root`. */
function nearestManifestDir(host: Host, root: string, file: string): string {
  return ancestors(dirnamePath(file), root).find((dir) => holdsManifest(host, dir)) ?? root;
}

/**
 * `seeds` and every declaration those reach, since one that is used keeps live what it
 * reaches, and with `inside` also every one declared inside a declaration so reached.
 */
function reached(graph: Graph, seeds: readonly string[], inside: boolean): readonly string[] {
  const within = new Map<number, number[]>();
  graph.parent.forEach((parent, at) => {
    if (inside) {
      within.set(parent, [...(within.get(parent) ?? []), at]);
    }
  });
  const found = new Set<number>();
  const pending = seeds.map((id) => graph.at(id)).filter((at) => at !== OUTSIDE);
  for (let at = pending.pop(); at !== undefined; at = pending.pop()) {
    if (!found.has(at)) {
      found.add(at);
      pending.push(...(graph.out[at] ?? []).map((edge) => edge.to), ...(within.get(at) ?? []));
    }
  }
  return [...found].flatMap((at) => graph.symbols[at]?.id ?? []);
}

/**
 * What the graph transfer reads of a read run: its merged reference graph and the facts
 * beside it, every per-project one read in the same session as the graph.
 */
function emitterInputOver(
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  read: ReadRun<EmitterExtra>,
  mode: Mode,
): EmitterInput {
  const targetRoot = scope.target.path;
  const run = runGraphOf(read, mode);
  const { projects } = read;
  const members = judgedMembers(host, targetRoot, read);
  return {
    config,
    run,
    deprecated: new Set(projects.flatMap((one) => one.extra.deprecated)),
    stores: storesOf(
      projects.map((one) => ({
        references: one.configured.references,
        support: new Set(one.configured.supportFiles ?? []),
        accessors: one.extra.accessors,
      })),
      read.exempt,
      mode,
    ),
    dependencies: dependenciesOf(
      host,
      targetRoot,
      read.workflows,
      [
        ...projects.map((one) => one.extra.needs),
        ...read.unjudged.map((one) => one.needs),
        configurationNeeds(read.conventionUses),
      ],
      members.read,
      members.unbuilt,
      read.nestedDirs,
    ),
    implementations: mergeImplementations(projects.map((one) => one.extra.implementations)),
    files: {
      tree: sourceTree(host, targetRoot),
      heldByInclusion: new Set(projects.flatMap((one) => one.extra.heldByInclusion)),
      generated: new Set(projects.flatMap((one) => [...one.extra.generated.keys()])),
      inOperands: new Set([
        ...projects.flatMap((one) => one.extra.inOperands),
        ...read.unjudged.flatMap((one) => one.inOperands),
      ]),
      expectedErrors: new Set(projects.flatMap((one) => one.extra.expectedErrors)),
      erased: new Set(projects.flatMap((one) => one.erased)),
      unseenLoads: projects.flatMap((one) => one.extra.unseenLoads),
      unsourced: unsourcedFiles(host, targetRoot, read),
      writtenRuns: writtenRuns(
        host,
        targetRoot,
        new Set(
          read.matrix.union.symbols.flatMap(({ kind, position }) =>
            kind === "file" ? [position.path] : [],
          ),
        ),
      ),
      unwrittenRuns: new Set(
        projects.flatMap((one) =>
          one.heldScripts
            .filter((held) => held.unwritten)
            .map(
              (held) =>
                relativePath(resolvePath(host.workingDirectory(), targetRoot), held.dir) ?? ".",
            ),
        ),
      ),
    },
    boundary: {
      consumers: {
        declared: scope.consumers.map((consumer) => moduleIdentity(host, consumer)),
        loaded: read.consumers.map((consumer) => consumer.id),
      },
      encapsulated: readManifest(host, targetRoot).declaresExports,
      filledOutside: new Set(projects.flatMap((one) => one.filledOutside)),
      possiblyLoaded: new Set(projects.flatMap((one) => one.possiblyLoaded)),
      addressed: new Set([...projects, ...read.unjudged].flatMap((one) => one.addressed)),
      carriers: {
        named: new Map(
          [
            ...Map.groupBy(
              projects.flatMap((one) => [...one.extra.carriers.named]),
              ([id]) => id,
            ),
          ].map(([id, entries]) => [id, [...new Set(entries.flatMap(([, named]) => named))]]),
        ),
      },
    },
    intraFunction: intraFunctionFacts(
      projects.map((one) => one.extra.parts),
      projects.flatMap((one) => one.configured.references),
      new Set([...read.exempt.map((one) => one.id), ...run.held]),
    ),
  };
}

/** The manifest entries every project of the run reads back to no file, in the first project's order. */
function unmappedEverywhere(
  projects: readonly { readonly unmappedEntries: readonly ManifestEntry[] }[],
): readonly ManifestEntry[] {
  const key = (entry: ManifestEntry): string => `${entry.dir}\u0000${entry.member}`;
  const [first, ...rest] = projects;
  const others = rest.map((one) => new Set(one.unmappedEntries.map(key)));
  const found = new Map<string, ManifestEntry>();
  for (const entry of first?.unmappedEntries ?? []) {
    if (others.every((one) => one.has(key(entry)))) {
      found.set(key(entry), entry);
    }
  }
  return [...found.values()];
}

/** One project of a run: the name the run gives it and the file it was opened from. */
interface RunProject {
  readonly id: string;
  /** The compiler configuration file, absolute. */
  readonly configFile: string;
}

/** What a report states about the run beside its findings. */
interface RunFacts {
  /**
   * Each configured declaration entry no project names a declaration by: its ref as the
   * configuration spells it, and the key that configured it.
   */
  readonly unmatchedDeclarations: readonly { readonly ref: string; readonly key: string }[];
  /** The projects the run analyzed, in the run's order. */
  readonly projects: readonly RunProject[];
  /** The rules that classified files as test files, each counted over every project at once. */
  readonly testFileRules: readonly TestFileRule[];
  /** Every consumer the run loaded beside the target, in the scope's order. */
  readonly consumers: readonly LoadedConsumer[];
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Every type error that skipped a unit, in the run's order. */
  readonly typeErrorSkips: readonly TypeErrorSkip[];
  /** Every `<script` start tag a component file holds that no block was read for, each once. */
  readonly componentWarnings: readonly ComponentWarning[];
  /** Per configuration whose component files the run cannot read, the reason. */
  readonly componentsUnread: readonly ComponentsUnread[];
  /** Per analyzed configuration, each library or option it names that the compiler does not have. */
  readonly unfound: readonly Unfound[];
  /** The relative specifiers of the run's unchecked JavaScript files that resolve to no file. */
  readonly unresolvedSpecifiers: readonly UnresolvedSpecifier[];
  /** The inputs the run could not read. */
  readonly unread: readonly UnreadInput[];
  /** The convention rows the run applied. */
  readonly conventionsApplied: readonly AppliedConvention[];
  /** The manifest entries no project of the run reads back to a file, each once. */
  readonly unmappedEntries: readonly ManifestEntry[];
  /** Per project, by its compiler configuration file, each package whose command strings name files it holds. */
  readonly heldScripts: readonly (HeldScripts & { readonly configFile: string })[];
  /** The loads of production files whose target the run cannot resolve, per configuration. */
  readonly unseenLoads: readonly UnseenLoad[];
  /** Every generated file of the run, by its path below the target root, each once. */
  readonly generated: ReadonlyMap<string, GeneratedFact>;
}

/** One configuration whose component files a run cannot read. */
interface ComponentsUnread {
  readonly configFile: string;
  readonly reason: string;
}

/** One run read for its graph transfer, beside what a report states about the run itself. */
export interface RunAnalysis {
  readonly run: RunFacts;
  /** What each project answered, in the run's order. */
  readonly configured: readonly Configured[];
  /** The run's inline directives, which the graph transfer sends as marks. */
  readonly suppressions: Suppressions;
  /** What the graph transfer reads: the run's merged reference graph and the facts beside it. */
  readonly input: EmitterInput;
}

/**
 * The run the scope and the configuration describe, read for its graph transfer: every
 * project's declarations, references, roots and exemption records merged into one graph,
 * the inline directives bound to the run's declarations, and the facts a report states
 * about the run. The host reads the ignore file and the baseline itself.
 */
export function runAnalysis(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  mode: Mode,
  detectors: Detectors = DETECTORS,
): RunAnalysis {
  const read = readEmitterRun(engine, host, scope, config, mode, detectors);
  return {
    run: runFactsOf(config, read),
    configured: read.projects.map((one) => one.configured),
    suppressions: inlineSuppressions(read.projects.map((one) => one.extra.directives)),
    input: emitterInputOver(host, scope, config, read, mode),
  };
}

/** What a report states about one read run beside its findings. */
function runFactsOf(config: ResolvedConfig, read: ReadRun<EmitterExtra>): RunFacts {
  return {
    projects: read.projects.flatMap((one) =>
      one.configured.configurations.map(({ id, configFile }) => ({ id, configFile })),
    ),
    testFileRules: testFileRulesOf(
      config.ts.test_files,
      read.projects.flatMap((one) => one.configured.testFiles),
      read.projects.flatMap((one) => one.configured.supportFiles ?? []),
    ),
    typeErrorSkips: read.projects.flatMap((one) => one.typeErrorSkips),
    componentWarnings: [
      ...new Map(
        read.projects
          .flatMap((one) => one.componentWarnings)
          .map((one) => [`${one.path}:${String(one.line)}:${one.reason}`, one] as const),
      ).values(),
    ],
    consumers: read.consumers,
    notBuilt: read.notBuilt,
    componentsUnread: read.componentsUnread,
    unfound: read.unfound,
    unresolvedSpecifiers: read.unresolvedSpecifiers,
    unread: read.unread,
    conventionsApplied: read.conventionsApplied,
    unmappedEntries: unmappedEverywhere(read.projects),
    heldScripts: read.projects.flatMap((one) =>
      one.configured.configurations.flatMap(({ configFile, paths }) =>
        one.heldScripts.map((held) => ({
          ...held,
          files: held.files.filter((file) => paths?.has(file) !== false),
          configFile,
        })),
      ),
    ),
    unseenLoads: read.projects.flatMap((one) => one.extra.unseenLoads),
    generated: new Map(read.projects.flatMap((one) => [...one.extra.generated])),
    unmatchedDeclarations: configuredDeclarations(config)
      .filter((_, at) => !read.projects.some((one) => one.extra.declarationsNamed[at] === true))
      .map((one) => ({ ref: configuredRef(one.entry), key: one.key })),
  };
}
