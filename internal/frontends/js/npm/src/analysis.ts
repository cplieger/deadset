/**
 * One run's passes, composed: the projects discovery names, opened in one snapshot of one
 * client, each read through the stages in dependency order, and the per-project answers
 * merged into the run's. The stages take a project's view, which only this composition
 * makes: a view carries a project's identity in its type so a handle cannot cross to
 * another project's checker, which holds only for views the session hands out.
 */

import { isStringLiteralLikeNode, type SourceFile } from "@typescript/native/ast";
import { lineOf, readComponent } from "./component-files.ts";
import { kindOf, type PartialConfig, type Provenance, type ResolvedConfig } from "./config.ts";
import { consumerReferences } from "./consumers.ts";
import {
  configuredDeclarations,
  configuredRef,
  declarationsNamed,
} from "./roots/configured-declarations.ts";
import { configurationNeeds, dependenciesOf, projectNeeds } from "./dependencies.ts";
import { carriersOf, NO_CARRIERS, type Carriers } from "./exposure.ts";
import { deprecatedDeclarations, type Deprecation } from "./deprecation.ts";
import { moduleIdentity, type LoadedConsumer, type NotBuilt } from "./load/discover.ts";
import type { LibraryUnfound } from "./load/classify.ts";
import { loadRun, type LoadedRun } from "./load/load.ts";
import type { AppliedConvention } from "./entries/conventions.ts";
import { readSources, type SourceFacts } from "./entries/sources.ts";
import { readWorkflows, type Workflows } from "./entries/workflow-steps.ts";
import { readEdgeSides } from "./edges.ts";
import type { EdgeSide } from "./findings/boundary.ts";
import {
  bindingsOf,
  distinctBindings,
  type BindingRecord,
  type Bindings,
  type Bound,
} from "./bindings.ts";
import { generatedFilesOf, type GeneratedFact } from "./exemptions/generated-file.ts";
import { inOperandNames } from "./findings/in-operands.ts";
import { sourceFilesOf } from "./source-files.ts";
import { DETECTORS, detection } from "./exemptions/detectors.ts";
import { exemptionsOf, settle, type Detectors, type Exemption } from "./exemptions/lifecycle.ts";
import { heldByInclusion, sourcePaths, sourceTree } from "./file-facts.ts";
import type { Finding } from "./finding.ts";
import { findingsPass, type PassResult } from "./findings-pass.ts";
import type { EmitterInput } from "./findings/emitter.ts";
import { unmatchedRootFindings, type SelfCheckFacts } from "./findings/self-check.ts";
import type { Host } from "./host.ts";
import { implementations, mergeImplementations } from "./findings/implementations.ts";
import { intraFunctionFacts, projectParts, type ProjectParts } from "./intra-function-parts.ts";
import { type Inventory, type InventorySymbol } from "./inventory.ts";
import { inventory } from "./inventory/enumerate.ts";
import { readManifest, type ManifestEntry } from "./roots/manifest.ts";
import { matrixOf, referenceKey, type Configured, type Matrix } from "./liveness/matrix.ts";
import {
  ancestors,
  dirnamePath,
  extensionOf,
  joinPath,
  relativePath,
  resolvePath,
} from "./paths.ts";
import type { UnansweredQuestion } from "./query.ts";
import { byPosition, isComponentFile, type Position } from "./position.ts";
import type { TypeErrorSkip, UnansweredCount } from "./report.ts";
import { skippedUnits, type SkippedUnit } from "./type-errors.ts";
import { references, type Reference } from "./references.ts";
import {
  rootSet,
  unmatchedEverywhere,
  type RootKind,
  type Roots,
  type HeldScripts,
} from "./roots/root-set.ts";
import type { Scope } from "./scope.ts";
import { decodedMembers, type Decoded } from "./exemptions/serialization-contract.ts";
import {
  schemaFacts,
  type Cap,
  type MemberRead,
  type SchemaFacts,
  type SchemaRead,
} from "./schema-reads.ts";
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
  withheldBy,
  type TestFileRule,
} from "./tests/file-class.ts";
import { testSupportFiles, type TestEvidence } from "./tests/support.ts";
import type { Engine, ProjectView } from "./session.ts";
import { accessorsOf, storesOf } from "./stores.ts";
import { bindRows, fixpoint, recordedRows, type Recorded } from "./suppression/baseline.ts";
import { readBaseline, readIgnoreFile } from "./suppression/documents.ts";
import {
  inlineDirectives,
  inlineSuppressions,
  type InlineDirective,
} from "./suppression/inline.ts";
import { isPartKind, type Suppressions } from "./suppression/records.ts";
import { sweep, type Sweep, type SweepPolicy } from "./liveness/sweep.ts";
import type { Mode } from "./tests/file-class.ts";
import { bytewise } from "./text/compare.ts";
import { holdsManifest, manifestAt } from "./fs/manifest.ts";
import { runDirectories } from "./entries/run-directories.ts";
import { globExpression } from "./text/glob.ts";

/** The setting whose source decides where a finding about a configured root sits. */
const ROOTS_SETTING = "roots.patterns";

/** One root of the run, merged across the projects that hold it. */
export interface RunRoot {
  /** The stable reference of the declaration the root names. */
  readonly ref: string;
  /** Where that declaration is written. */
  readonly position: Position;
  readonly kind: RootKind;
  readonly source: string;
  /** The configurations whose project holds this root, in the run's order. */
  readonly configurations: readonly string[];
}

/** The root set of one run, and the findings about the roots the configuration names. */
export interface RunRoots {
  /**
   * The configurations the run analyzed, each by the name discovery gives its
   * project, in discovery order: the order a declared matrix lists them in.
   */
  readonly configurations: readonly string[];
  /**
   * Every root of the run, ordered by the site of its declaration, then by kind, then
   * by the string that named it. A root several projects hold is one entry naming each.
   */
  readonly roots: readonly RunRoot[];
  /** One finding per configured root or pattern that named nothing in any project. */
  readonly findings: readonly Finding[];
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Every question the checker could not answer, each once. */
  readonly unanswered: readonly UnansweredQuestion[];
}

/**
 * The document that supplied one setting, below the target root, or the empty
 * string where the setting came from no document of the target. Both paths are
 * resolved against the working directory before one is read below the other, so a
 * relative target and a relative document name the same place.
 */
function documentOf(
  host: Host,
  provenance: Provenance,
  setting: string,
  targetRoot: string,
): string {
  const origin = provenance.get(setting);
  if (origin === undefined || origin.source === "default" || origin.source === "flag") {
    return "";
  }
  const document = resolvePath(host.workingDirectory(), origin.label);
  return relativePath(resolvePath(host.workingDirectory(), targetRoot), document) ?? "";
}

/** What every stage after the root set reads of one project. */
interface ProjectRead {
  readonly configuration: string;
  /** The compiler configuration file the project was opened from, absolute. */
  readonly configFile: string;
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
  /** The binding identities its generated files publish (`bindings.6`, `bindings.7`). */
  readonly bindings: Bindings;
  /** What the project's entry sources enter and name, read once. */
  readonly sources: SourceFacts;
  /** Whether the run formed the program to resolve its modules as Node does (program.36). */
  readonly formedForNode: boolean;
}

/** One target project the run analyzes, as its stage is handed it. */
interface OpenedProject {
  readonly configuration: string;
  /** Enumerates and roots the project; called only inside the stage it was handed to. */
  readonly read: () => ProjectRead;
}

/** What reading a loaded run's projects answered. */
interface ProjectsRead<Answer> {
  readonly answers: readonly Answer[];
  /** Every reference a consumer makes to a declaration of the target, each once. */
  readonly references: readonly Reference[];
  /** The declarations a consumer's read rules held, each once. */
  readonly consumerHeld: readonly string[];
  /** The test files below the target root no project the run reads holds, parsed. */
  readonly outsideTests: readonly OutsideTest[];
  /** The target root's workflow steps, git hooks and makefile, read once for every project. */
  readonly workflows: Workflows;
}

/**
 * Reads every project the load phase analyzes through `stage`, which enumerates and roots one
 * if it reads it, and each declared consumer's project for its references to the target,
 * in the same snapshot. A type error in an own file skips the unit holding it.
 */
function readProjects<Answer>(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: PartialConfig,
  stage: <Brand>(project: ProjectView<Brand>, opened: OpenedProject) => Answer,
): LoadedRun<ProjectsRead<Answer>> {
  const targetRoot = scope.target.path;
  const absoluteRoot = resolvePath(host.workingDirectory(), targetRoot);
  const testPatterns = config.ts.test_files.map(globExpression);
  const parse = (fileName: string, text: string) => engine.parseSourceFile(fileName, text);
  return loadRun(engine, host, scope, config, ({ plan, classified, runFiles }) => {
    const { packages, conventions } = plan;
    const workflows = readWorkflows(host, targetRoot);
    const options = {
      host,
      manifest: packages.manifest,
      otherPackages: packages.entries,
      patterns: config.roots.patterns,
      entryFiles: config.ts.entry_files,
      parse,
      publishedAPI: config.target.kind !== undefined && kindOf(config.target.kind) === "library",
      publishedMembers: packages.published,
      runFiles,
    };
    const heldFiles = new Set<string>();
    const answers = classified.analyzed.map(({ plan: planned, project, skips, referenceOnly }) => {
      const read = (): ProjectRead => {
        const held = inventory(project, host, targetRoot);
        const own = sourceFilesOf(project, targetRoot);
        const sources = readSources({
          host,
          targetRoot,
          files: own,
          parse,
          testFiles: config.ts.test_files,
          conventions,
          workflows,
        });
        const rooted = rootSet(project, held, targetRoot, { ...options, sources, skips });
        const generated = generatedFilesOf(own, sources.generated);
        return {
          configuration: planned.id,
          configFile: project.configFile,
          held,
          rooted,
          typeErrorSkips: skips.map((one) => one.record),
          skipped: skippedUnits(skips, absoluteRoot),
          referenceOnly: project
            .ownSourceFiles()
            .filter((file) => referenceOnly(file.fileName))
            .flatMap((file) => relativePath(absoluteRoot, file.fileName) ?? []),
          generated,
          bindings: bindingsOf(
            own.byPath,
            generated,
            new Map(
              held.symbols
                .filter((one) => one.kind === "file")
                .map((one) => [one.position.path, one.ref]),
            ),
            held.declarations,
          ),
          sources,
          formedForNode: formedForNode(planned),
        };
      };
      for (const file of project.ownSourceFiles()) {
        heldFiles.add(relativePath(absoluteRoot, file.fileName) ?? file.fileName);
      }
      return stage(project, { configuration: planned.id, read });
    });
    const consumed = new Map<string, Reference>();
    const consumerHeld = new Set<string>();
    for (const { project, consumer } of classified.consumed) {
      const side = { id: consumer.id, root: consumer.path };
      const read = consumerReferences(project, host, targetRoot, side, config, parse);
      for (const reference of read.references) {
        consumed.set(referenceKey(reference), reference);
      }
      for (const id of read.held) {
        consumerHeld.add(id);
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
      references: [...consumed.values()],
      consumerHeld: [...consumerHeld],
      outsideTests,
      workflows,
    };
  });
}

/** The projects one run analyzes, and what reading them left out. */
interface RunProjects {
  /** Each configuration the run analyzes, by the name discovery gives its project, in discovery order. */
  readonly configurations: readonly string[];
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Every question the checker could not answer, each once. */
  readonly unanswered: readonly UnansweredQuestion[];
}

/**
 * The projects the run the scope and the configuration describe analyzes, each read
 * for the errors and setup failures that decide whether it is analyzed, dropped or
 * fails the run, exactly as the analysis reads them.
 */
export function runProjects(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: PartialConfig,
): RunProjects {
  const read = readProjects(
    engine,
    host,
    scope,
    config,
    (_project, opened) => opened.configuration,
  );
  return {
    configurations: read.result.answers,
    notBuilt: read.classified.notBuilt,
    unanswered: read.unanswered,
  };
}

/**
 * The root set of the run the scope and the configuration describe.
 *
 * A configured string is a finding when it names nothing in every project, and the
 * finding sits in the document that declared the roots.
 */
export function runRoots(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  provenance: Provenance,
): RunRoots {
  const targetRoot = scope.target.path;
  const read = readProjects(engine, host, scope, config, (_project, opened) => opened.read());
  const projects = read.result.answers;

  const configurations: string[] = [];
  const merged = new Map<string, Omit<RunRoot, "configurations"> & { configurations: string[] }>();
  for (const answer of projects) {
    const configuration = answer.configuration;
    configurations.push(configuration);
    const symbols = new Map(answer.held.symbols.map((symbol) => [symbol.id, symbol]));
    for (const root of answer.rooted.liveUnderReachability) {
      const symbol = symbols.get(root.id);
      if (symbol === undefined) {
        continue;
      }
      const key = [root.id, root.kind, root.source].join("\u0000");
      const held = merged.get(key);
      if (held === undefined) {
        merged.set(key, {
          ref: symbol.ref,
          position: symbol.position,
          kind: root.kind,
          source: root.source,
          configurations: [configuration],
        });
      } else if (!held.configurations.includes(configuration)) {
        held.configurations.push(configuration);
      }
    }
  }

  const ordered = [...merged.values()].sort(
    (a, b) =>
      byPosition(a.position, b.position) ||
      bytewise(a.kind, b.kind) ||
      bytewise(a.source, b.source),
  );
  const unmatched = unmatchedEverywhere(
    config.roots.patterns,
    projects.map((answer) => answer.rooted),
  );
  return {
    configurations,
    roots: ordered,
    findings: unmatchedRootFindings(
      unmatched,
      documentOf(host, provenance, ROOTS_SETTING, targetRoot),
    ),
    notBuilt: read.classified.notBuilt,
    unanswered: read.unanswered,
  };
}

/** The production mode a configuration sets: a consumer's test reference is classed as `analysis.consumer_tests` says. */
export function productionMode(config: PartialConfig): Mode {
  return {
    production: true,
    consumerTestsProduction: config.analysis.consumer_tests === "production",
  };
}

/** The run's sweep, beside the matrix it judged. */
export interface RunSweep {
  readonly matrix: Matrix;
  readonly sweep: Sweep;
  /**
   * The data members the open retention holds back: the findings stage withholds a
   * finding whose own subject is one as an `allow` severity would, its component with it.
   */
  readonly opened: ReadonlySet<string>;
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Every question the checker could not answer, each once. */
  readonly unanswered: readonly UnansweredQuestion[];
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
  readonly configFile: string;
  readonly configured: Configured;
  readonly exempt: readonly Exemption[];
  /**
   * The open retention's records, one per data member, which hold nothing live: the
   * findings stage withholds each member's own finding.
   */
  readonly opened: readonly Exemption[];
  /** The declarations of the project a failed checker question holds (`SweepPolicy.unanswered`). */
  readonly unanswered: readonly string[];
  /** The files and exports of the project a command string holds (`RootSet.commandHeld`). */
  readonly commandHeld: readonly string[];
  /** The declarations of the project a read only its name answers may be (`SweepPolicy.byNameHeld`). */
  readonly byNameHeld: readonly string[];
  /** The data members a generic declared outside the analysis fills, which it may read. */
  readonly filledOutside: readonly string[];
  /** What its hand-written production code does with its generated declarations. */
  readonly schema: SchemaFacts;
  /** What only a bundler's retry of an import Node leaves unresolved names (program.38). */
  readonly possiblyLoaded: readonly string[];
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
  /** The declarations its read rules held where the checker did not answer. */
  readonly held: readonly string[];
  readonly possiblyLoaded: readonly string[];
  readonly testFiles: readonly string[];
  readonly evidence: readonly Exemption[];
  readonly componentFiles: readonly string[];
  readonly componentWarnings: readonly ComponentWarning[];
  /** Per own file below the target root, the module specifiers its imports write. */
  readonly imports: ReadonlyMap<string, readonly string[]>;
  /** The data members its production code decodes into. */
  readonly decoded: Decoded;
  readonly schema: SchemaFacts;
  readonly extra: Extra;
}

/** What a run read of its projects before any sweep: the matrix, its exemptions, and each project's answers. */
interface ReadRun<Extra> {
  readonly matrix: Matrix;
  /** Every side of a declared cross-language edge that names a symbol of this language. */
  readonly edges: readonly EdgeSide[];
  readonly exempt: readonly Exemption[];
  /** Every project's open retention records. */
  readonly opened: readonly Exemption[];
  /** The declarations of the run a failed checker question holds, each once. */
  readonly unansweredHeld: readonly string[];
  /** The files and exports of the run a command string holds, each once. */
  readonly commandHeld: readonly string[];
  /** The declarations of the run a read only its name answers may be, a consumer's included, each once. */
  readonly byNameHeld: readonly string[];
  readonly projects: readonly SweptProject<Extra>[];
  /** Every declared consumer, each loaded, in the scope's order. */
  readonly consumers: readonly LoadedConsumer[];
  /** Whether the scope declares a consumer, loaded or not. */
  readonly declaresConsumers: boolean;
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Every question the checker could not answer, each once. */
  readonly unanswered: readonly UnansweredQuestion[];
  /** Per configuration whose component files the run cannot read, the reason. */
  readonly componentsUnread: readonly ComponentsUnread[];
  /** Per analyzed configuration, each library it names that the compiler cannot find. */
  readonly librariesUnfound: readonly LibraryUnfound[];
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
  const edges = readEdgeSides(host, targetRoot);
  const detect = detection(host, targetRoot, config, consumers, detectors, edges);
  const directories = runDirectories(host, targetRoot, (fileName, text) =>
    engine.parseSourceFile(fileName, text),
  );
  const read = readProjects<ReadProject<Extra>>(engine, host, scope, config, (project, opened) => {
    const projectRead = opened.read();
    const testFile = targetTestFile(projectRead.sources.testFiles);
    const resolved = references(project, projectRead.held, targetRoot, {
      testFile,
      directories,
      formedForNode: projectRead.formedForNode,
    });
    const testFiles = testFilePaths(project, targetRoot, testFile);
    const evidence = detect({ project, held: projectRead.held, generated: projectRead.generated });
    const components = project.ownSourceFiles().filter(isComponentFile);
    const injected = project.program
      .getSourceFileNames()
      .some((name) => name.endsWith(`/node_modules/${GLOBALS_RUNNER}/globals.d.ts`));
    const pathOf = (file: (typeof components)[number]): string =>
      relativePath(targetRoot, file.fileName) ?? file.fileName;
    const generatedFile = (file: SourceFile): boolean =>
      projectRead.generated.has(relativePath(targetRoot, file.fileName) ?? "");
    return {
      projectRead,
      references: resolved.references,
      held: resolved.held,
      possiblyLoaded: resolved.possiblyLoaded,
      testFiles,
      evidence,
      componentFiles: components.map(pathOf),
      imports: new Map(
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
      ),
      componentWarnings: components.flatMap((file) =>
        readComponent(file.originalText, extensionOf(file.fileName)).warnings.map((warning) => ({
          path: pathOf(file),
          line: lineOf(file.originalText, warning.offset),
          reason: warning.reason,
        })),
      ),
      decoded: decodedMembers(
        project,
        projectRead.held,
        productionFiles(project, targetRoot, testFiles),
        consumers,
      ),
      schema: schemaFacts(
        project,
        projectRead.held,
        targetRoot,
        productionFiles(project, targetRoot, testFiles).filter((file) => !generatedFile(file)),
        generatedFile,
        projectRead.bindings,
        resolved.references,
        [...projectRead.rooted.liveUnderReachability.map((root) => root.id), ...resolved.held],
      ),
      extra: extra(
        project,
        projectRead,
        resolved.references,
        testFiles,
        resolved.unseenLoads.map((position) => ({
          configuration: projectRead.configuration,
          position,
        })),
      ),
    };
  });
  const outsidePaths = read.result.outsideTests.map((one) => one.path);
  const withOutside = read.result.answers.map((one) => ({
    ...one,
    references: [
      ...one.references,
      ...outsideTestReferences(read.result.outsideTests, one.projectRead.held, targetRoot),
    ],
    testFiles: [...one.testFiles, ...outsidePaths],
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
    testEvidence(host, targetRoot, withOutside),
  );
  // A member a decode fills or a copy carries is written: a value decoded and sent again
  // carries it on, as is every field a schema serializer's construction or decode writes.
  const written = new Set([
    ...countedWrites(
      [...withOutside.flatMap((one) => one.references), ...read.result.references],
      support,
      mode,
    ),
    ...withOutside.flatMap((one) => [
      ...one.decoded.filled,
      ...one.decoded.parsed,
      ...one.decoded.copied,
      ...one.schema.written,
    ]),
  ]);
  const settled = settle(
    withOutside.map((one) => ({
      records: one.evidence.filter((record) => record.open === undefined),
      held: one.projectRead.held,
      testFiles: new Set([...one.testFiles, ...support]),
    })),
    {
      references: [...withOutside.flatMap((one) => one.references), ...read.result.references],
      written,
      mode,
    },
  );
  const answers = withOutside.map((one, index): SweptProject<Extra> => {
    const { projectRead } = one;
    const exempt = settled[index]?.records ?? [];
    const made = [...one.references, ...(settled[index]?.references ?? [])];
    const held = new Set(projectRead.held.symbols.map((symbol) => symbol.position.path));
    const supportFiles = [...support].filter((path) => held.has(path)).sort(bytewise);
    const testUsedFiles = [...testUsed].filter((path) => held.has(path)).sort(bytewise);
    const configured: Configured = {
      configuration: projectRead.configuration,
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
      configFile: projectRead.configFile,
      configured,
      exempt,
      opened: one.evidence.filter((record) => record.open !== undefined),
      unanswered: [
        ...projectRead.held.unanswered,
        ...projectRead.rooted.unanswered,
        ...one.held,
        ...exempt.filter((record) => record.unanswered === true).map((record) => record.id),
        ...one.decoded.unanswered,
      ],
      commandHeld: projectRead.rooted.commandHeld,
      byNameHeld: made
        .filter((reference) => reference.guessed === true)
        .map((reference) => reference.to),
      filledOutside: one.decoded.filled,
      schema: one.schema,
      possiblyLoaded: one.possiblyLoaded,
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
    edges,
    exempt: exemptionsOf(projects.flatMap((one) => one.exempt)),
    opened: projects.flatMap((one) => one.opened),
    unansweredHeld: [
      ...new Set([...answers.flatMap((one) => one.unanswered), ...read.result.consumerHeld]),
    ],
    commandHeld: [...new Set(answers.flatMap((one) => one.commandHeld))],
    byNameHeld: [
      ...new Set([
        ...answers.flatMap((one) => one.byNameHeld),
        ...consumed.filter((one) => one.guessed === true).map((one) => one.to),
      ]),
    ],
    projects,
    consumers: read.plan.discovery.consumers,
    declaresConsumers: scope.consumers.length > 0,
    notBuilt: read.classified.notBuilt,
    unanswered: read.unanswered,
    componentsUnread: read.plan.workspace?.componentsUnread ?? [],
    librariesUnfound: read.classified.librariesUnfound,
    unresolvedSpecifiers: read.classified.unresolvedSpecifiers,
    unread: read.plan.unread,
    conventionsApplied: read.plan.conventions.applied,
    conventionUses: read.plan.conventions.uses,
    memberDirs: read.plan.packages.members,
    nestedDirs: read.plan.packages.nested,
    workflows: read.result.workflows,
  };
}

/**
 * The declarations a write the mode counts stores into, a write a test-support file
 * makes being a test's.
 */
function countedWrites(
  references: readonly Reference[],
  support: ReadonlySet<string>,
  mode: Mode,
): ReadonlySet<string> {
  return new Set(
    references.flatMap((reference) =>
      reference.use === "write" && !withheldBy(mode, reference, support) ? [reference.to] : [],
    ),
  );
}

/**
 * The declarations every reference the mode counts stores into, a loaded consumer's
 * reference counting as a read: what the write-only kind would report but for a record.
 */
function writtenOnly<Extra>(read: ReadRun<Extra>, mode: Mode): ReadonlySet<string> {
  const written = new Set<string>();
  const readSome = new Set<string>();
  for (const { configured } of read.projects) {
    const support = new Set(configured.supportFiles ?? []);
    for (const reference of configured.references) {
      if (withheldBy(mode, reference, support)) {
        continue;
      }
      if (reference.use === "write" && reference.consumer === undefined) {
        written.add(reference.to);
      } else {
        readSome.add(reference.to);
      }
    }
  }
  return new Set([...written].filter((id) => !readSome.has(id)));
}

/** The sweep of a run read once, under one set of marks. */
function sweptOf<Extra>(
  read: ReadRun<Extra>,
  input: Pick<SweepPolicy, "marked" | "mode">,
): RunSweep {
  const componentFiles = [...new Set(read.projects.flatMap((one) => one.componentFiles))].sort(
    bytewise,
  );
  const writeOnly = writtenOnly(read, input.mode);
  const swept = sweep(read.matrix, {
    ...input,
    exempt: read.exempt,
    unanswered: read.unansweredHeld,
    commandHeld: read.commandHeld,
    byNameHeld: read.byNameHeld,
    componentFiles,
    unseenCallers: !read.declaresConsumers,
    writeOnly,
  });
  // The open retention seeds nothing: the sweep is the run's own, and the findings stage
  // withholds a retained member's finding as an `allow` severity would. It lists a member
  // the sweep judges dead, the write-only kind would report, or another record retains.
  const dead = new Set(swept.candidates.map((candidate) => candidate.id));
  const kept = new Set(swept.retained.map((record) => record.id));
  // An accessor is code, which the write-only kind never names, so only a dead one lists.
  const listed = read.opened.filter(
    (record) =>
      dead.has(record.id) ||
      kept.has(record.id) ||
      (writeOnly.has(record.id) && record.open?.accessor !== true),
  );
  const byId = new Map<string, Exemption[]>();
  for (const record of [...swept.retained, ...exemptionsOf(listed)]) {
    byId.set(record.id, [...(byId.get(record.id) ?? []), record]);
  }
  return {
    matrix: read.matrix,
    sweep: {
      ...swept,
      retained: read.matrix.union.symbols.flatMap((symbol) => byId.get(symbol.id) ?? []),
    },
    opened: new Set(read.opened.map((record) => record.id)),
    notBuilt: read.notBuilt,
    unanswered: read.unanswered,
    skipped: read.projects.flatMap((one) => one.skipped),
  };
}

/**
 * Sweeps the run the scope and the configuration describe. Each project's references and
 * exemptions are read against its own inventory while its view is open; the projects then
 * merge into one matrix in run order, swept under the caller's marks and mode with every
 * project's exemptions. A record found in one configuration holds in every configuration
 * that holds its declaration, because an exemption evidences a use the analysis cannot see.
 * A project that carries an error ends the run before any project is swept.
 */
export function runSweep(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  input: Pick<SweepPolicy, "marked" | "mode">,
  detectors: Detectors = DETECTORS,
): RunSweep {
  return sweptOf(
    readRun(engine, host, scope, config, input.mode, detectors, () => undefined),
    input,
  );
}

/** What each project contributes to the facts every emitter reads beside the sweep. */
interface EmitterExtra {
  readonly deprecation: Deprecation;
  readonly accessors: ReturnType<typeof accessorsOf>;
  readonly needs: ReturnType<typeof projectNeeds>;
  readonly implementations: ReturnType<typeof implementations>;
  readonly heldByInclusion: readonly string[];
  readonly generated: ReadonlyMap<string, GeneratedFact>;
  readonly bindings: Bindings;
  readonly inOperands: readonly string[];
  readonly rooted: Roots;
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
  const run = readRun(
    engine,
    host,
    scope,
    config,
    mode,
    detectors,
    (project, read, references, testFiles, unseenLoads) => {
      const parts = projectParts(project, read.held, references, targetRoot);
      return {
        deprecation: deprecatedDeclarations(project, read.held),
        accessors: accessorsOf(project, read.held),
        needs: projectNeeds(
          project,
          read.held,
          host,
          targetRoot,
          (fileName, text) => engine.parseSourceFile(fileName, text),
          read.sources.configuration,
          read.sources.workflows,
        ),
        implementations: implementations(project, read.held),
        heldByInclusion: heldByInclusion(project, targetRoot),
        generated: read.generated,
        bindings: read.bindings,
        inOperands: inOperandNames(project, targetRoot, testFiles),
        rooted: read.rooted,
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
  // Whether a declaration carries the marker decides its code, so one whose answer went
  // unread is reported by nothing.
  const unread = run.projects.flatMap((one) => one.extra.deprecation.unanswered);
  return unread.length === 0
    ? run
    : { ...run, unansweredHeld: [...new Set([...run.unansweredHeld, ...unread])] };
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

/** The directory of the nearest `package.json` at or above a file, inside `root`, else `root`. */
function nearestManifestDir(host: Host, root: string, file: string): string {
  return ancestors(dirnamePath(file), root).find((dir) => holdsManifest(host, dir)) ?? root;
}

/**
 * The input every emitter reads over one sweep of a read run: the facts beside the sweep
 * each emitter reads, every per-project one read in the same session as the sweep.
 */
export function emitterInputOver(
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  read: ReadRun<EmitterExtra>,
  input: Pick<SweepPolicy, "marked" | "mode">,
  selfCheck: SelfCheckFacts,
): EmitterInput {
  const targetRoot = scope.target.path;
  const swept = sweptOf(read, input);
  const { projects } = read;
  const members = judgedMembers(host, targetRoot, read);
  return {
    config,
    swept,
    deprecated: new Set(projects.flatMap((one) => one.extra.deprecation.deprecated)),
    stores: storesOf(
      projects.map((one) => ({
        references: one.configured.references,
        support: new Set(one.configured.supportFiles ?? []),
        accessors: one.extra.accessors,
      })),
      swept.sweep.exempt,
      input.mode,
    ),
    dependencies: dependenciesOf(
      host,
      targetRoot,
      read.workflows,
      [...projects.map((one) => one.extra.needs), configurationNeeds(read.conventionUses)],
      swept.sweep.candidates.map((candidate) => candidate.id),
      members.read,
      members.unbuilt,
      read.nestedDirs,
    ),
    implementations: mergeImplementations(projects.map((one) => one.extra.implementations)),
    files: {
      tree: sourceTree(host, targetRoot),
      heldByInclusion: new Set(projects.flatMap((one) => one.extra.heldByInclusion)),
      generated: new Set(projects.flatMap((one) => [...one.extra.generated.keys()])),
      inOperands: new Set(projects.flatMap((one) => one.extra.inOperands)),
      unseenLoads: projects.flatMap((one) => one.extra.unseenLoads),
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
      edges: read.edges,
      filledOutside: new Set(projects.flatMap((one) => one.filledOutside)),
      possiblyLoaded: new Set(projects.flatMap((one) => one.possiblyLoaded)),
      carriers: {
        named: new Map(
          [
            ...Map.groupBy(
              projects.flatMap((one) => [...one.extra.carriers.named]),
              ([id]) => id,
            ),
          ].map(([id, entries]) => [id, [...new Set(entries.flatMap(([, named]) => named))]]),
        ),
        unread: new Set(projects.flatMap((one) => [...one.extra.carriers.unread])),
      },
    },
    selfCheck,
    intraFunction: intraFunctionFacts(
      projects.map((one) => one.extra.parts),
      projects.flatMap((one) => one.configured.references),
      new Set([...swept.sweep.exempt.map((one) => one.id), ...swept.sweep.held.keys()]),
    ),
  };
}

/** One run read for its findings: the input swept with and without its suppressions' marks. */
export interface AnalysisInputs {
  /** The run swept under the marks of every bound suppression record. */
  readonly marked: EmitterInput;
  /** The same run swept with no mark, which is what a record would have withheld. */
  readonly unmarked: EmitterInput;
  /** The run's suppression records and refusals, in reading order. */
  readonly suppressions: Suppressions;
}

/** One run read once, and analyzed under any set of baseline rows without reading it again. */
interface AnalysisReader {
  readonly run: RunFacts;
  readonly configured: readonly Configured[];
  /** The declarations of the run, which a baseline row binds against. */
  readonly symbols: readonly InventorySymbol[];
  /** The inputs of the run under the directives, the ignore file and the baseline given. */
  readonly inputsUnder: (baseline: Suppressions) => AnalysisInputs;
}

/**
 * Reads the run the scope and the configuration describe for its findings. The inline
 * directives, the ignore file's entries and the baseline's rows are bound before any
 * sweep, and the run is swept once under every bound record's mark and once under none,
 * so a record is decided against the finding its code would have produced. The
 * configuration family reports the refused suppressions and the roots that named nothing.
 * Beside the inputs it answers the projects and test-file rules a report names.
 */
function readAnalysis(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  provenance: Provenance,
  mode: Mode,
  detectors: Detectors,
): AnalysisReader {
  const targetRoot = scope.target.path;
  const read = readEmitterRun(engine, host, scope, config, mode, detectors);
  const symbols = read.matrix.union.symbols;
  const fixed = [
    inlineSuppressions(read.projects.map((one) => one.extra.directives)),
    readIgnoreFile(host, targetRoot, symbols),
  ];
  const inputsUnder = (baseline: Suppressions): AnalysisInputs =>
    inputsOver(host, scope, config, provenance, mode, read, [...fixed, baseline]);
  return {
    run: {
      projects: read.projects.map((one) => ({
        id: one.configured.configuration,
        configFile: one.configFile,
      })),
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
      unanswered: read.unanswered,
      componentsUnread: read.componentsUnread,
      librariesUnfound: read.librariesUnfound,
      unresolvedSpecifiers: read.unresolvedSpecifiers,
      unread: read.unread,
      conventionsApplied: read.conventionsApplied,
      unmappedEntries: unmappedEverywhere(read.projects),
      heldScripts: read.projects.flatMap((one) =>
        one.heldScripts.map((held) => ({ ...held, configFile: one.configFile })),
      ),
      unseenLoads: read.projects.flatMap((one) => one.extra.unseenLoads),
      generated: new Map(read.projects.flatMap((one) => [...one.extra.generated])),
      bindings: distinctBindings(read.projects.flatMap((one) => one.extra.bindings.records)),
      schema: runSchema(read.projects),
    },
    configured: read.projects.map((one) => one.configured),
    symbols,
    inputsUnder,
  };
}

/** The inputs of one read run under the suppression documents given, in reading order. */
function inputsOver(
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  provenance: Provenance,
  mode: Mode,
  read: ReadRun<EmitterExtra>,
  documents: readonly Suppressions[],
): AnalysisInputs {
  const targetRoot = scope.target.path;
  const suppressions: Suppressions = {
    records: documents.flatMap((one) => one.records),
    refusals: documents.flatMap((one) => one.refusals),
  };
  const facts: SelfCheckFacts = {
    refusals: suppressions.refusals,
    unmatchedRoots: unmatchedEverywhere(
      config.roots.patterns,
      read.projects.map((one) => one.extra.rooted),
    ),
    rootsDocument: documentOf(host, provenance, ROOTS_SETTING, targetRoot),
    unmatchedDeclarations: configuredDeclarations(config)
      .filter((_, at) => !read.projects.some((one) => one.extra.declarationsNamed[at] === true))
      .map((one) => ({
        ref: configuredRef(one.entry),
        key: one.key,
        document: documentOf(host, provenance, one.key, targetRoot),
      })),
  };
  const marked = [
    ...new Set(
      suppressions.records
        .filter((record) => !isPartKind(record.code))
        .map((record) => record.bound),
    ),
  ].filter((id) => id !== "");
  return {
    marked: emitterInputOver(host, scope, config, read, { marked, mode }, facts),
    unmarked: emitterInputOver(host, scope, config, read, { marked: [], mode }, facts),
    suppressions,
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
export interface RunProject {
  readonly id: string;
  /** The compiler configuration file, absolute. */
  readonly configFile: string;
}

/** What a report states about the run beside its findings. */
interface RunFacts {
  /** The projects the run analyzed, in the run's order. */
  readonly projects: readonly RunProject[];
  /** The rules that classified files as test files, each counted over every project at once. */
  readonly testFileRules: readonly TestFileRule[];
  /** Every consumer the run loaded beside the target, in the scope's order. */
  readonly consumers: readonly LoadedConsumer[];
  /** The derived configurations the run dropped. */
  readonly notBuilt: readonly NotBuilt[];
  /** Every question the checker could not answer, each once. */
  readonly unanswered: readonly UnansweredQuestion[];
  /** Every type error that skipped a unit, in the run's order. */
  readonly typeErrorSkips: readonly TypeErrorSkip[];
  /** Every `<script` start tag a component file holds that no block was read for, each once. */
  readonly componentWarnings: readonly ComponentWarning[];
  /** Per configuration whose component files the run cannot read, the reason. */
  readonly componentsUnread: readonly ComponentsUnread[];
  /** Per analyzed configuration, each library it names that the compiler cannot find. */
  readonly librariesUnfound: readonly LibraryUnfound[];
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
  /** Every binding record the run's generated files publish, each once. */
  readonly bindings: readonly BindingRecord[];
  /** What the carrier sweep reads of the run's generated files and hand code. */
  readonly schema: RunSchema;
}

/** The schema facts of every project of a run, joined. */
interface RunSchema {
  readonly bound: readonly Bound[];
  readonly opaque: ReadonlySet<string>;
  readonly reads: readonly SchemaRead[];
  readonly memberReads: readonly MemberRead[];
  /** Per consumer record's symbol, its cap: persistence where projects give both. */
  readonly caps: ReadonlyMap<string, Cap>;
}

/** {@link RunSchema} over a run's projects. */
function runSchema(
  projects: readonly {
    readonly schema: SchemaFacts;
    readonly extra: { readonly bindings: Bindings };
  }[],
): RunSchema {
  const caps = new Map<string, Cap>();
  for (const [symbol, cap] of projects.flatMap((one) => [...one.schema.caps])) {
    if (caps.get(symbol) !== "persistence") {
      caps.set(symbol, cap);
    }
  }
  return {
    bound: projects.flatMap((one) => one.extra.bindings.bound),
    opaque: new Set(projects.flatMap((one) => one.extra.bindings.opaque)),
    reads: projects.flatMap((one) => one.schema.reads),
    memberReads: projects.flatMap((one) => one.schema.memberReads),
    caps,
  };
}

/** One configuration whose component files a run cannot read. */
interface ComponentsUnread {
  readonly configFile: string;
  readonly reason: string;
}

/** The findings of one run, beside what a report states about the run itself. */
export interface RunAnalysis {
  readonly result: PassResult;
  readonly run: RunFacts;
  /** The sweep the findings were decided over, under the mark of every bound record. */
  readonly swept: RunSweep;
  /** What each project answered, in the run's order, which the sweep was built from. */
  readonly configured: readonly Configured[];
}

/**
 * The analysis of the run the scope and the configuration describe: the run read with its
 * suppressions bound, every emitter's findings with the suppressions applied and the
 * declared edges evaluated, the projects and test-file rules the report names, and the sweep
 * an explanation reads.
 */
export function runAnalysis(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  provenance: Provenance,
  mode: Mode,
  detectors: Detectors = DETECTORS,
): RunAnalysis {
  const reader = readAnalysis(engine, host, scope, config, provenance, mode, detectors);
  const inputs = reader.inputsUnder(readBaseline(host, scope.target.path, reader.symbols));
  return analysisOf(reader, inputs);
}

/**
 * One count per configuration of the run with something the run cannot answer: each question
 * the checker left unanswered in its project, a formed program's manifest that does not parse
 * or cannot be read, and a package whose command strings name files the project holds, each
 * counted as one, with how many of its own declarations the sweep holds for any reason.
 */
export function unansweredCounts(analysis: RunAnalysis): readonly UnansweredCount[] {
  const held = analysis.swept.sweep.held;
  return analysis.run.projects.flatMap((project) => {
    const questions =
      analysis.run.unanswered.filter((one) => one.configFile === project.configFile).length +
      analysis.run.unread.filter(
        (one) => one.kind === "manifest" && one.configFile === project.configFile,
      ).length +
      analysis.run.heldScripts.filter(
        (one) => one.configFile === project.configFile && one.files.length > 0,
      ).length;

    if (questions === 0) {
      return [];
    }
    const symbols = analysis.configured.find((one) => one.configuration === project.id)?.symbols;
    const declarations = new Set((symbols ?? []).map((one) => one.id).filter((id) => held.has(id)));
    return [{ configuration: project.id, questions, declarations: declarations.size }];
  });
}

function analysisOf(reader: AnalysisReader, inputs: AnalysisInputs): RunAnalysis {
  return {
    result: findingsPass(inputs),
    run: reader.run,
    swept: inputs.marked.swept,
    configured: reader.configured,
  };
}

/** A baseline write: the analysis of its first round, and the rows its fixpoint holds. */
interface BaselineWrite {
  /** The first round, which reads no baseline. */
  readonly first: RunAnalysis;
  /** The rows that remain when a round records no row and removes none, in recording order. */
  readonly rows: readonly Recorded[];
}

/**
 * The fixpoint a baseline write records. The first round reads no baseline; each later
 * round reads the rows recorded so far, and records a row for each recordable finding and
 * reports each row whose every record is stale.
 */
export function runBaselineWrite(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: ResolvedConfig,
  provenance: Provenance,
  mode: Mode,
  reason: string,
  detectors: Detectors = DETECTORS,
): BaselineWrite {
  const reader = readAnalysis(engine, host, scope, config, provenance, mode, detectors);
  let first: RunAnalysis | undefined;
  const rows = fixpoint((read) => {
    const analysis = analysisOf(reader, reader.inputsUnder(bindRows(read, reason, reader.symbols)));
    first ??= analysis;
    return {
      recorded: recordedRows(analysis.result.findings),
      stale: analysis.result.stale.filter((record) => record.mechanism === "baseline"),
    };
  });
  if (first === undefined) {
    throw new Error("a baseline write ran no round");
  }
  return { first, rows };
}
