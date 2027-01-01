import { API, SymbolFlags } from "@typescript/native/sync";
import type {
  APIRequestGenerator,
  CreateSnapshotProgramParams,
  Diagnostic,
  ModuleResolutionEntry,
  ModuleResolver,
  NodeHandle,
  Project,
  Program,
  Snapshot,
  Symbol as TSSymbol,
  TimingInfo,
} from "@typescript/native/sync";
import type { Node, SourceFile, StringLiteralLikeNode } from "@typescript/native/ast";
import {
  componentLayer,
  configurationMembers,
  mapperManifest,
  textOnDisk,
} from "./component-layer.ts";
import type { Host, TemporaryDirectory } from "./host.ts";
import { joinPath } from "./paths.ts";
import { message } from "./product.ts";
import { queriesOf, type Queries } from "./query.ts";
import { MANIFEST } from "./fs/manifest.ts";

/**
 * The compiler the analysis reads through: a client over a protocol to a separate
 * process, so every accessor call is a round trip and a run holds one client and one
 * snapshot. It is an interface because a snapshot reports whether it is disposed and not
 * how many a client opened, so the run's count of them is observed at this seam.
 */
export interface Engine {
  /**
   * Resolves one compiler configuration file, or throws with the reason it cannot
   * be read. The result is spelled through the client's own signature: the type the
   * compiler package returns here is not one of its exported names.
   */
  parseConfigFile(file: string): ReturnType<API["parseConfigFile"]>;
  /** Resolves one configuration's JSON as if `configFile` held it, which no file need. */
  parseConfigJson(json: unknown, configFile: string): ReturnType<API["parseConfigFile"]>;
  /**
   * Opens one snapshot holding every project named and every program described, the
   * programs in the order given in the snapshot's operation. A project named in
   * `configurations` is opened from that configuration text, which the snapshot alone
   * holds. A snapshot with a `base` has its files and its configurations as the base read
   * them, whatever is written to the disk since, and works out every type anew.
   */
  createSnapshot(
    openProjects: readonly string[],
    createPrograms?: readonly CreateSnapshotProgramParams[],
    configurations?: ReadonlyMap<string, string>,
    base?: Snapshot,
  ): Snapshot;
  /**
   * Whether the snapshots read component files. A described program reads none, because
   * the compiler gives a program no content mapper.
   */
  readonly readsComponents: boolean;
  /**
   * A module resolver answering each entry's import with the entry's file, and every
   * other import as the compiler resolves it.
   */
  createModuleResolver(
    options: CreateSnapshotProgramParams["compilerOptions"],
    entries: readonly ModuleResolutionEntry[],
  ): ModuleResolver;
  /** Parses one file's text outside every program. */
  parseSourceFile(fileName: string, text: string): SourceFile;
  /** Sends many questions in one round trip and answers each, in order. */
  batch<T>(questions: readonly APIRequestGenerator<T>[]): T[];
  /**
   * Puts one question to a project's checker, by the accessor's name and the locations
   * it asks about. Every guarded question passes through here, so a caller that
   * observes or fails questions does it at this seam.
   */
  ask<T>(accessor: string, locations: () => readonly string[], question: () => T): T;
  /** Round-trip latency, bytes transferred and server time, when collection is on. */
  getTimingInfo(): TimingInfo;
  /** Releases the client and the process behind it. */
  close(): void;
}

/** The most questions one round trip carries. */
const BATCH = 2048;

/** Asks one question of every item, in round trips of at most {@link BATCH}, answers in order. */
export function batched<T, A>(
  engine: Engine,
  items: readonly T[],
  question: (item: T) => APIRequestGenerator<A>,
): A[] {
  const answers: A[] = [];
  for (let at = 0; at < items.length; at += BATCH) {
    answers.push(...engine.batch(items.slice(at, at + BATCH).map(question)));
  }
  return answers;
}

/** How a run opens its compiler client. */
export interface EngineOptions {
  /** Collect per-request timing. */
  readonly collectTiming: boolean;
  /**
   * The component files every snapshot reads. Present, every configuration a snapshot opens
   * takes this analyzer's mapper in place of its own, or no mapper where no extension is
   * listed, and with an extension the client runs that mapper from a temporary directory the
   * close removes. Absent, the configurations are opened as they are and no mapper runs.
   */
  readonly components?: ComponentReading;
}

/** Which files a run reads as component files, and the host that runs their mapper. */
interface ComponentReading {
  /** The file name extensions of component files, `ts.component_extensions`. */
  readonly extensions: readonly string[];
  readonly host: Host;
}

/** The configuration files the `references` of one configuration, or one program, name. */
export function referencesOf({
  projectReferences,
}: {
  readonly projectReferences?: readonly { readonly path: string }[] | undefined;
}): readonly string[] {
  // The parse answers a directory reference as the directory; the compiler reads a
  // path not ending `.json` as its `tsconfig.json`:
  // https://github.com/microsoft/typescript-go/blob/89d5d5b2849a0db0957065889ca58536fa6d2e4a/internal/core/projectreference.go#L18
  return (projectReferences ?? []).map(({ path }) =>
    path.endsWith(".json") ? path : joinPath(path, "tsconfig.json"),
  );
}

/**
 * Opens the compiler client the analysis reads through.
 *
 * Closing twice releases once: a run that fails before its snapshot opens closes
 * the client where it failed, and the outer release runs whatever happened, so the
 * second call has nothing left to do.
 */
export function openEngine(options: EngineOptions): Engine {
  const { components } = options;
  let mapper: TemporaryDirectory | undefined;
  if (components !== undefined && components.extensions.length > 0) {
    const made = components.host.temporaryDirectory();
    try {
      components.host.writeDocument(joinPath(made.path, MANIFEST), [
        mapperManifest(components.host.componentMapperCommand()),
      ]);
    } catch (error: unknown) {
      made.remove();
      throw error;
    }
    mapper = made;
  }
  const api = new API({
    collectTiming: options.collectTiming,
    ...(mapper === undefined ? {} : { runExternalCode: true }),
  });
  let closed = false;
  const parsed = new Map<string, { readonly text: string; readonly file: SourceFile }>();
  const parseSourceFile = (fileName: string, text: string): SourceFile => {
    // Every project of a run reads the same files outside its program, so one parse serves all.
    const known = parsed.get(fileName);
    if (known?.text === text) {
      return known.file;
    }
    const retained = api.createSourceFile(fileName, text);
    try {
      parsed.set(fileName, { text, file: retained.sourceFile });
      return retained.sourceFile;
    } finally {
      retained.dispose();
    }
  };
  // A configuration may have any name, and the parser reads JSON only under this extension.
  const parseConfiguration = (text: string): SourceFile =>
    parseSourceFile("/configuration.json", text);
  const referencedBy = new Map<string, readonly string[]>();
  /**
   * `configFiles` and every configuration they reference, transitively, each once and each
   * on disk: the compiler reads a referenced configuration too, and runs the mapper it names
   * for a file of its project. One whose members cannot be told throws, naming it.
   */
  const reachedFrom = (host: Host, configFiles: readonly string[]): readonly string[] => {
    const reached = new Set<string>();
    const pending = [...configFiles];
    for (let file = pending.pop(); file !== undefined; file = pending.pop()) {
      if (reached.has(file) || host.kindOf(file) !== "file") {
        continue;
      }
      reached.add(file);
      let named = referencedBy.get(file);
      if (named === undefined) {
        try {
          configurationMembers(parseConfiguration(textOnDisk(host, file)));
        } catch (error: unknown) {
          throw new Error(`${file}: ${message(error)}`, { cause: error });
        }
        named = referencesOf(api.parseConfigFile(file));
        referencedBy.set(file, named);
      }
      pending.push(...named);
    }
    return [...reached];
  };
  return {
    parseConfigFile: (file) => {
      if (components !== undefined) {
        reachedFrom(components.host, [file]);
      }
      return api.parseConfigFile(file);
    },
    parseConfigJson: (json, configFile) =>
      api.parseJsonConfigFileContent(json, { configFileName: configFile }),
    createSnapshot: (openProjects, createPrograms, configurations = new Map(), base) => {
      const opening = {
        openProjects: [...openProjects],
        ...(createPrograms === undefined ? {} : { createPrograms: [...createPrograms] }),
      };
      if (base !== undefined) {
        // A project the base holds open would bring the types it has worked out.
        const files = base.update({
          closeProjects: base.getProjects().flatMap((project) => project.configFileName ?? []),
        });
        try {
          return files.update(opening);
        } finally {
          files.dispose();
        }
      }
      return api.createSnapshot({
        ...opening,
        ...(components === undefined
          ? configurations.size === 0
            ? {}
            : { fileSystem: { kind: "layer", files: Object.fromEntries(configurations) } }
          : {
              fileSystem: componentLayer(
                components.host,
                [
                  ...configurations.keys(),
                  ...reachedFrom(components.host, [
                    ...openProjects.filter((file) => !configurations.has(file)),
                    ...[...configurations].flatMap(([configFileName, text]) =>
                      referencesOf(
                        api.parseJsonConfigFileContent(JSON.parse(text), { configFileName }),
                      ),
                    ),
                    ...(createPrograms ?? []).flatMap(({ options: built }) =>
                      referencesOf({ projectReferences: built?.projectReferences }),
                    ),
                  ]),
                ],
                mapper === undefined
                  ? undefined
                  : { extensions: components.extensions, packageDirectory: mapper.path },
                parseConfiguration,
                configurations,
              ),
            }),
      });
    },
    readsComponents: mapper !== undefined,
    // Entries, not a resolveModuleName callback: this fallback resolves with the importing
    // file's project-reference options, which the compiler never passes to a callback.
    createModuleResolver: (options, entries) =>
      api.createModuleResolver(options, {
        moduleResolutions: { fallback: "resolve", entries: [...entries] },
      }),
    parseSourceFile,
    batch: <T>(questions: readonly APIRequestGenerator<T>[]) =>
      api.batch<readonly APIRequestGenerator<T>[]>(...questions),
    ask: (_accessor, _locations, question) => question(),
    getTimingInfo: () => api.getTimingInfo(),
    close: () => {
      if (closed) {
        return;
      }
      closed = true;
      try {
        api.close();
      } finally {
        mapper?.remove();
      }
    },
  };
}

/**
 * A node of one project's program, carried with that project's identity. `Brand` is a
 * type parameter and never a value: each visitor introduces its own, so two projects'
 * handle types do not exchange and a handle cannot reach another project's checker. The
 * cross-project step compares rendered positions, never handles.
 */
export interface Handle<Brand> {
  readonly node: Node;
  /** Present only in the type: the project this handle belongs to. */
  readonly project?: Brand;
}

/** One project's program and checker, together with the handles they accept. */
export interface ProjectView<Brand> {
  /** The compiler configuration file this project was opened from. */
  readonly configFile: string;
  /** The configurations the project was joined of, where it is one program over several. */
  readonly joined?: readonly CompiledFor[];
  /** The project's program, whose walk is local to this process. */
  readonly program: Program;
  /**
   * The questions the project's checker answers. Every one is a round trip, and one that
   * fails ends the run.
   */
  readonly queries: Queries;
  /**
   * The files the project's configuration names, as the project reads them, so a
   * component file a mapper reads is among them.
   */
  readonly rootFiles: readonly string[];
  /** The source files the program holds that are the target's own. */
  ownSourceFiles(): readonly SourceFile[];
  /**
   * The keys of the target's own files, which is how a declaration handle names the
   * file it is in.
   */
  ownPaths(): ReadonlySet<string>;
  /**
   * The file the compiler's module resolution names for each module specifier of this
   * project's files, in order, or `undefined` where it names none.
   */
  resolvedFileNames(specifiers: readonly StringLiteralLikeNode[]): (string | undefined)[];
  /** A handle to one node of this project's program. */
  handle(node: Node): Handle<Brand>;
  /**
   * The symbols a batch of this project's nodes resolve to, in the order the handles
   * were given, in runs of at most `cap`. The batch is how a file's identifiers reach
   * the checker, and `undefined` marks a node the batch did not resolve.
   */
  symbolsAt(handles: readonly Handle<Brand>[], cap?: number): (TSSymbol | undefined)[];
  /**
   * The symbol one node resolves to, asked for that node alone. The accessor behind
   * it takes one identifier and offers no array form, so it answers only for the
   * residue a batch left unresolved. A node that is not an identifier has no such
   * answer.
   */
  resolvedSymbolAt(handle: Handle<Brand>): TSSymbol | undefined;
  /**
   * The symbol the value of one shorthand property assignment names, which is the
   * declaration `{ a }` reads; the symbol the property's own name resolves to is the
   * property the literal declares. The handle names the assignment, not its name.
   */
  shorthandValueAt(handle: Handle<Brand>): TSSymbol | undefined;
  /**
   * The symbol one alias names, one link along: an import or export specifier
   * resolves to the declaration it carries forward, or to the next alias of a chain.
   * `undefined` where the symbol is no alias, or where the alias resolves to nothing.
   */
  aliasStepOf(symbol: TSSymbol): TSSymbol | undefined;
  /**
   * The node one symbol's declaration handle names, read in this project's program, or
   * `undefined` where this program does not hold that file. A symbol is shared by every
   * project of the snapshot and remembers the one it was first seen in, so the project is
   * named here, or the answer would come from whichever project reached the symbol first.
   * The read is local once the file has been fetched.
   */
  declarationAt(handle: NodeHandle): Handle<Brand> | undefined;
}

/**
 * The source files of one program that `own` admits, in the program's order, none of
 * them one of the compiler's default libraries.
 */
function filesOwned(
  program: Program,
  own: (fileName: string, fromExternalLibrary: boolean) => boolean,
): readonly SourceFile[] {
  return (
    program
      .getSourceFileNames()
      // The metadata decides which files belong to the target, and it is read by
      // name. Fetching each file first and filtering afterwards costs one round
      // trip per library file the answer then discards, and a program holds far
      // more library files than target files.
      .filter((name) => {
        const metadata = program.getSourceFileMetadata(name);
        return (
          metadata !== undefined &&
          !metadata.isDefaultLibrary &&
          own(name, metadata.isFromExternalLibrary)
        );
      })
      .map((name) => program.getSourceFile(name))
      .filter((file): file is SourceFile => file !== undefined)
  );
}

function viewOf<Brand>(project: Project, configFile: string, engine: Engine): ProjectView<Brand> {
  const queries = queriesOf(
    project.checker,
    configFile,
    (questions) => engine.batch(questions),
    (accessor, locations, question) => engine.ask(accessor, locations, question),
  );
  // The snapshot is never updated, so a project's own file set is the same answer
  // every time it is asked for. It is read once because the question is not free:
  // deciding it consults the metadata of every file the program holds, the compiler's
  // own library files included, and a run asks for the set once per pass.
  let ownFiles: readonly SourceFile[] | undefined;
  let ownKeys: ReadonlySet<string> | undefined;
  const ownSourceFiles = (): readonly SourceFile[] => {
    ownFiles ??= filesOwned(project.program, (_name, fromExternalLibrary) => !fromExternalLibrary);
    return ownFiles;
  };
  return {
    configFile,
    program: project.program,
    rootFiles: project.parsedCommandLine.fileNames,
    queries,
    ownSourceFiles,
    ownPaths: () => {
      ownKeys ??= new Set(ownSourceFiles().map((file) => file.path));
      return ownKeys;
    },
    resolvedFileNames: (specifiers) =>
      batched(engine, specifiers, (node) =>
        project.program.getResolvedModuleFromModuleSpecifier.gen(
          node,
          node.getSourceFile().fileName,
        ),
      ).map((resolved) =>
        resolved === undefined || resolved.resolvedFileName === ""
          ? undefined
          : resolved.resolvedFileName,
      ),
    handle: (node) => ({ node }),
    symbolsAt: (handles, cap) =>
      queries.symbolsAt(
        handles.map(({ node }) => node),
        cap,
      ),
    resolvedSymbolAt: ({ node }) => queries.resolvedSymbol(node),
    shorthandValueAt: ({ node }) => queries.shorthandValue(node),
    aliasStepOf: (symbol) => {
      // The step is asked of an alias only: asked of any other symbol, the compiler
      // fails an assertion and the session ends.
      if ((symbol.flags & SymbolFlags.Alias) === 0) {
        return undefined;
      }
      // An alias the checker synthesizes declares nothing, the default a module that assigns
      // its export gets under esModuleInterop, and the immediate step fails on it while the
      // whole resolution answers.
      const held =
        symbol.declarations.length === 0
          ? queries.aliased(symbol)
          : queries.immediateAliased(symbol);
      // An alias that resolves to nothing answers with the checker's own unknown
      // symbol, which declares nothing; a symbol that is no alias answers with
      // nothing at all.
      return held?.declarations.length === 0 ? undefined : held;
    },
    declarationAt: (handle) => {
      const node = handle.resolve(project);
      return node === undefined ? undefined : { node };
    },
  };
}

/**
 * The same project, its own source files narrowed to the ones `keep` admits. A consumer's
 * program holds the target's files it imports beside its own, and a pass that enumerates
 * the target's declarations in that program reads those files alone.
 */
export function narrowedTo<Brand>(
  project: ProjectView<Brand>,
  keep: (file: SourceFile) => boolean,
): ProjectView<Brand> {
  let kept: readonly SourceFile[] | undefined;
  let keys: ReadonlySet<string> | undefined;
  const ownSourceFiles = (): readonly SourceFile[] => {
    kept ??= project.ownSourceFiles().filter(keep);
    return kept;
  };
  return {
    ...project,
    ownSourceFiles,
    ownPaths: () => {
      keys ??= new Set(ownSourceFiles().map((file) => file.path));
      return keys;
    },
  };
}

/**
 * The same project, its own source files the ones `own` admits among every file its
 * program holds, given whether the compiler reached the file as a library's.
 */
export function ownedAs<Brand>(
  project: ProjectView<Brand>,
  own: (fileName: string, fromExternalLibrary: boolean) => boolean,
): ProjectView<Brand> {
  let owned: readonly SourceFile[] | undefined;
  let keys: ReadonlySet<string> | undefined;
  const ownSourceFiles = (): readonly SourceFile[] => {
    owned ??= filesOwned(project.program, own);
    return owned;
  };
  return {
    ...project,
    ownSourceFiles,
    ownPaths: () => {
      keys ??= new Set(ownSourceFiles().map((file) => file.path));
      return keys;
    },
  };
}

/** Every diagnostic set a project is refused for carrying an error in. */
export interface ProjectDiagnostics {
  readonly syntactic: readonly Diagnostic[];
  readonly semantic: readonly Diagnostic[];
  readonly configParsing: readonly Diagnostic[];
  /** The program's diagnostics placed in no file, each once, its `fileName` undefined. */
  readonly unplaced: readonly Diagnostic[];
  /** The line and column of one offset into one of the program's files, counted from one. */
  readonly locate: (
    fileName: string,
    offset: number,
  ) => { line: number; column: number } | undefined;
}

/**
 * The program's diagnostics placed in no file. The per-file sets never carry one; the
 * client answers its `fileName` as `null`, and the global set repeats the program set:
 * https://github.com/microsoft/typescript-go/blob/89d5d5b2849a0db0957065889ca58536fa6d2e4a/internal/api/session.go#L3726-L3752
 */
function unplacedOf(program: Program): readonly Diagnostic[] {
  const seen = new Set<string>();
  return [...program.getGlobalDiagnostics(), ...program.getProgramDiagnostics()]
    .filter((diagnostic) => diagnostic.fileName == null)
    .filter((diagnostic) => {
      const key = `${String(diagnostic.code)}\u0000${diagnostic.text}`;
      const fresh = !seen.has(key);
      seen.add(key);
      return fresh;
    })
    .map((diagnostic) => ({ ...diagnostic, fileName: undefined }));
}

/** The diagnostic sets one project carries, read before any analysis. */
export function diagnosticsOf<Brand>(project: ProjectView<Brand>): ProjectDiagnostics {
  return {
    syntactic: project.program.getSyntacticDiagnostics(),
    semantic: project.queries.overFiles(
      "getSemanticDiagnostics",
      project.ownSourceFiles(),
      (file) => project.program.getSemanticDiagnostics(file?.fileName),
    ),
    configParsing: project.program.getConfigFileParsingDiagnostics(),
    unplaced: unplacedOf(project.program),
    locate: (fileName, offset) => {
      const file = project.program.getSourceFile(fileName);
      if (file === undefined || offset < 0 || offset > file.text.length) {
        return undefined;
      }
      const { line, character } = file.getLineAndCharacterOfPosition(offset);
      return { line: line + 1, column: character + 1 };
    },
  };
}

/** One configuration a project is read for: its options, and the target's files it compiles. */
export interface CompiledFor {
  readonly configFile: string;
  readonly options: ReturnType<Program["getCompilerOptions"]> & Readonly<Record<string, unknown>>;
  readonly files: readonly string[];
}

/** The configurations one project is read for: those joined into it, or its own alone. */
export function compiledFor<Brand>(project: ProjectView<Brand>): readonly CompiledFor[] {
  return (
    project.joined ?? [
      {
        configFile: project.configFile,
        options: { ...project.program.getCompilerOptions() },
        files: project.ownSourceFiles().map((file) => file.fileName),
      },
    ]
  );
}

/** How a snapshot builds one configuration other than by opening the project it names. */
export type ProgramBuild =
  | { readonly kind: "program"; readonly params: CreateSnapshotProgramParams }
  /** A configuration only the snapshot holds, at a path no file has. */
  | { readonly kind: "configuration"; readonly file: string; readonly text: string };

/** Reads one project while the compiler holds it open, and answers with nothing of it. */
export type Within = <Result>(use: (project: ProjectView<unknown>) => Result) => Result;

/** One session's projects, valid only while it runs. */
interface OpenedSession {
  /**
   * One view per configuration the snapshot opened a project for, in the order named. What
   * a question to one makes the compiler work out is kept to the end of the session.
   */
  readonly views: readonly ProjectView<unknown>[];
  /**
   * Opens one configuration of {@link views} in a snapshot of its own while `use` runs, so
   * what the compiler works out for it is released before the next. Its files are those the
   * session's snapshot has read. `build` opens a program of its own under that name instead.
   */
  readonly apart: (configFile: string, build?: ProgramBuild) => Within;
}

/** How one session opens its configurations. */
interface SessionOptions {
  /** How the snapshot builds each configuration it does not open as its project. */
  readonly programs?: ReadonlyMap<string, ProgramBuild> | undefined;
}

/**
 * The projects one snapshot holds for the configurations named, by configuration file. A
 * project opened from a written configuration is the project of the configuration
 * `written` maps it to.
 */
function projectsOf(
  snapshot: Snapshot,
  built: readonly string[],
  written: ReadonlyMap<string, string>,
): ReadonlyMap<string, Project> {
  const opened = new Map<string, Project>();
  for (const project of snapshot.getProjects()) {
    if (project.configFileName !== undefined) {
      opened.set(written.get(project.configFileName) ?? project.configFileName, project);
    }
  }
  (snapshot.operation.createdPrograms ?? []).forEach((program, at) => {
    const project = snapshot.getProject(program.id);
    const configFile = built[at];
    if (project !== undefined && configFile !== undefined) {
      opened.set(configFile, project);
    }
  });
  return opened;
}

/**
 * Opens every project the compiler configurations name in one never updated snapshot of one
 * client, and hands them to `use` while the client answers; every snapshot and the client are
 * then released. A configuration `options.programs` describes is built as that program, or
 * opened from the configuration it writes. One the snapshot holds nothing for has no view.
 */
export function openSession<Result>(
  engine: Engine,
  configFiles: readonly string[],
  options: SessionOptions,
  use: (opened: OpenedSession) => Result,
): Result {
  const programs = options.programs ?? new Map<string, ProgramBuild>();
  const open = <Answer>(
    opening: readonly string[],
    read: (views: readonly ProjectView<unknown>[], snapshot: Snapshot) => Answer,
    base?: Snapshot,
    builds = programs,
  ): Answer => {
    const built: string[] = [];
    const params: CreateSnapshotProgramParams[] = [];
    const written = new Map<string, string>();
    const texts = new Map<string, string>();
    for (const configFile of opening) {
      const program = builds.get(configFile);
      if (program?.kind === "program") {
        built.push(configFile);
        params.push(program.params);
      } else if (program?.kind === "configuration") {
        written.set(program.file, configFile);
        texts.set(program.file, program.text);
      }
    }
    const snapshot = engine.createSnapshot(
      [...opening.filter((configFile) => !builds.has(configFile)), ...written.keys()],
      params.length === 0 ? undefined : params,
      texts,
      base,
    );
    try {
      const opened = projectsOf(snapshot, built, written);
      const views: ProjectView<unknown>[] = [];
      for (const configFile of opening) {
        const project = opened.get(configFile);
        if (project !== undefined) {
          views.push(viewOf(project, configFile, engine));
        }
      }
      return read(views, snapshot);
    } finally {
      snapshot.dispose();
    }
  };
  try {
    return open(configFiles, (views, snapshot) =>
      use({
        views,
        apart: (configFile, build) => (read) => {
          const only = ([view]: readonly ProjectView<unknown>[]) => {
            if (view === undefined) {
              throw new Error(`${configFile} opened no project`);
            }
            return read(view);
          };
          if (build !== undefined) {
            return open([configFile], only, snapshot, new Map([[configFile, build]]));
          }
          return configFiles.length === 1 ? only(views) : open([configFile], only, snapshot);
        },
      }),
    );
  } finally {
    engine.close();
  }
}
