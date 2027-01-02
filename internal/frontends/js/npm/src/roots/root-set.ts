/**
 * The root set of one project: every declaration kept live without a reference, and why.
 * Every root seeds reachability and none counts as a reference; a root of a kind that
 * names a caller is live under reference counting too, which the sweep decides, so a
 * published export, which only supposes a consumer, stays a reference-counting candidate.
 */

import type { SourceFile } from "@typescript/native/ast";
import { aliasChains } from "../alias-chain.ts";
import { filesNamedBy, outsideChain, type ParseFile } from "../entries/configuration-files.ts";
import type { EntryRule, SourceFacts } from "../entries/sources.ts";
import { relativeSpecifiers } from "../entries/static-module.ts";
import type { Host } from "../host.ts";
import { nodeKey, type Inventory, type InventorySymbol } from "../inventory.ts";
import type { Manifest, ManifestEntry } from "./manifest.ts";
import { ancestors, dirnamePath, relativePath, resolvePath } from "../paths.ts";
import { byPosition } from "../position.ts";
import type { ProjectView } from "../session.ts";
import { sourceFilesOf, type SourceFiles } from "../source-files.ts";
import { typeQueryAliases } from "../type-query-alias.ts";
import { bytewise } from "../text/compare.ts";
import { holdsManifest, manifestAt } from "../fs/manifest.ts";
import { globExpression } from "../text/glob.ts";
import { heldWords, type HeldText } from "../commands/held.ts";
import { spelledFiles } from "../text/named-files.ts";
import type { Workflows } from "../entries/workflow-steps.ts";
import {
  filesByName,
  outputName,
  SOURCE_EXTENSION,
  sourcesNamed,
  type FilesByName,
} from "../source-names.ts";
import { publishedAPI, reachedTypes, releaseTagged } from "./published-reach.ts";
import { skippedRoots, type Skip } from "../type-errors.ts";
import { mergedOutsideInterfaces } from "../augmentations.ts";

/** Why one declaration is a root. */
export type RootKind =
  /** A file `ts.entry_files` names, and what it exports. */
  | "entry-file"
  /** A file the manifest names as an importable entry point, and what it exports outside the published API. */
  | "manifest-entry"
  /** A file the manifest names as a command, and what it exports outside the published API. */
  | "manifest-binary"
  /** A file a manifest's script names or runs, as `commands/read.ts` reads it, and what it exports. */
  | "script"
  /**
   * A global a declaration file declares as an alias of a module's export, and the
   * module declarations around it: a use of the global is a use of the export.
   */
  | "type-query-alias"
  /** A declaration a consumer of a library target can name. */
  | "published-api"
  /** A declaration the types of a value an entry file exports reach, which the code loading it may name. */
  | "entry-reach"
  /** A declaration the types of a value a test file's runner-called export reach: a test reference only. */
  | "test-reach"
  /** A declaration of a function or statement a type error skipped, and what it may have selected. */
  | "type-error"
  /** An ambient global interface merging into one declared outside the target, and its holders. */
  | "global-augmentation"
  /** A file a tool or the platform enters by its own convention, and what it exports where the tool reads it. */
  | EntryRule;

/** The root kinds by which a consumer importing the package reaches a declaration. */
export const PUBLISHING: ReadonlySet<RootKind> = new Set<RootKind>([
  "manifest-entry",
  "published-api",
]);

/**
 * The root kinds that name a file without entering it by its exports: a configuration
 * string, a script token of any command string, a manifest's `bin` and the `src` of an
 * HTML file's script run the file, and no tool reads a name it exports.
 */
const RUN_ONLY: ReadonlySet<RootKind> = new Set<RootKind>([
  "configuration-string",
  "script",
  "workflow-step",
  "manifest-binary",
  "html-entry",
]);

/**
 * Whether a root of one kind enters its file or its declaration by the names the code that
 * loads it may read, as the precondition of `DS1503` reads an entry file. A publishing root
 * supposes a consumer instead, and an entry reach enters no file.
 */
export function entersByExports(kind: RootKind): boolean {
  return (
    !PUBLISHING.has(kind) && !RUN_ONLY.has(kind) && kind !== "entry-reach" && kind !== "test-reach"
  );
}

/**
 * Whether a root kind holds its declaration without code the analysis does not see naming
 * it: one that runs its file, and the reach of an entry file's exported types, which the
 * code loading the entry may name only through that export.
 */
export function runOnly(kind: RootKind): boolean {
  return !entersByExports(kind) && !PUBLISHING.has(kind) && kind !== "test-reach";
}

/** One declaration the analysis keeps live under reachability, and why. */
export interface Root {
  /** The identifier of the declaration, as the inventory spells it. */
  readonly id: string;
  readonly kind: RootKind;
  /**
   * The string from a document that named this root: the entry-file or test-file pattern
   * that matched, the manifest member that named the file, the file-name convention a tool
   * looks for, or the literal a configuration or a call writes. It is empty where a rule
   * alone decided the root.
   */
  readonly source: string;
}

/** One project's roots, and every configured string that named nothing in it. */
export interface Roots {
  /**
   * Every root of this project, live under reachability, ordered by the site of the
   * declaration it names, then by kind, then by the string that named it. A declaration
   * rooted for several reasons appears once per reason, so an explanation names each.
   */
  readonly liveUnderReachability: readonly Root[];
  /**
   * Every declaration the types of a value a test file's runner-called export reach, of kind
   * `test-reach`: the runner holds the value (references-ts.43), and test code's reach is a
   * test reference (tests.3), so only the run that counts test references reads these.
   */
  readonly reachedByTests: readonly Root[];
  /** Each file of {@link heldScripts} and every declaration its export table names. */
  readonly commandHeld: readonly string[];
  /** Every manifest entry naming a file to import or run that reads back to no file of this project. */
  readonly unmappedEntries: readonly ManifestEntry[];
  /** Every package whose command strings, in what no command reader understands, name an own file no root enters with all it exports. */
  readonly heldScripts: readonly HeldScripts[];
}

/** One package's command strings, and the own files they name that no root enters with all they export. */
export interface HeldScripts {
  /** The package's directory, absolute. */
  readonly dir: string;
  /** Each file, by its path below the target root. */
  readonly files: readonly string[];
  /** Whether a word that may write the file a command runs writes no path text (`roots.13`). */
  readonly unwritten: boolean;
}

/** What decides the roots beside the declarations themselves. */
export interface RootOptions {
  /** The platform the configuration files beside the program are read from. */
  readonly host: Host;
  /** The target's own manifest. */
  readonly manifest: Manifest;
  /**
   * The entry points the target's other packages name, its workspace's members and the
   * packages below it, each already marked published or not by its own manifest's rule.
   */
  readonly otherPackages?: readonly ManifestEntry[] | undefined;
  /** `ts.entry_files` from the resolved configuration. */
  readonly entryFiles: readonly string[];
  /** What the project's entry sources enter, read once. */
  readonly sources: SourceFacts;
  /** The type errors that skipped a unit of the project's own files. */
  readonly skips: readonly Skip[];
  /** The parser the configuration files no program holds are read with, where they are read. */
  readonly parse?: ParseFile | undefined;
  /** Whether the target is a library, so a consumer outside it reaches its published API. */
  readonly publishedAPI: boolean;
  /**
   * The directories of the workspace members whose manifest is not private, each a library
   * inside the target whose entries are published API whatever the target's kind.
   */
  readonly publishedMembers?: ReadonlySet<string> | undefined;
  /** The files the configurations read from a file hold, so a file another configuration compiles is no outside file. */
  readonly runFiles?: ReadonlySet<string> | undefined;
}

/** Whether one declaration is written below the directory of a published workspace member. */
function inPublishedMember(
  held: Inventory,
  id: string,
  root: string,
  members: ReadonlySet<string> | undefined,
): boolean {
  const path = held.symbols.find((symbol) => symbol.id === id)?.position.path;
  if (path === undefined || members === undefined) {
    return false;
  }
  const file = resolvePath(root, path);
  return [...members].some((dir) => file.startsWith(`${dir}/`));
}

/** The kind of root each role of a manifest entry makes. */
const ENTRY_KINDS = {
  import: "manifest-entry",
  run: "manifest-binary",
  script: "script",
} as const satisfies Record<ManifestEntry["role"], RootKind>;

/** The rules whose rooted files a manifest target is read back to by name. */
const READ_BACK_RULES: ReadonlySet<EntryRule> = new Set([
  "configuration-file",
  "configuration-string",
  "html-entry",
  "html-import",
]);

/** Whether no `package.json` sits between one file and the manifest's directory, which holds it. */
function ofPackage(host: Host, dir: string, file: string): boolean {
  const between = ancestors(dirnamePath(file), dir);
  return between.length > 0 && !between.slice(0, -1).some((at) => holdsManifest(host, at));
}

/**
 * The rooted files one manifest target reads back to by its {@link outputName}: a rooted
 * file of the manifest's own package whose path below the manifest's directory, without its
 * source extension, ends with that name at a directory boundary.
 */
function readBackByName(
  host: Host,
  entry: ManifestEntry,
  rooted: readonly SourceFile[],
): readonly SourceFile[] {
  const dir = resolvePath(host.workingDirectory(), entry.dir);
  const name = outputName(dir, resolvePath(host.workingDirectory(), entry.path));
  if (name === "") {
    return [];
  }
  const found = new Map<string, SourceFile>();
  for (const file of rooted) {
    const path = relativePath(dir, file.fileName)?.replace(SOURCE_EXTENSION, "");
    if (
      path !== undefined &&
      (path === name || path.endsWith(`/${name}`)) &&
      ofPackage(host, dir, file.fileName)
    ) {
      found.set(file.fileName, file);
    }
  }
  return [...found.values()];
}

/**
 * The files of this project one manifest target is built from as far as names tell
 * ({@link sourcesNamed}), where nothing else reads it back. The files of every
 * configuration of the run compete, but for this project's test files.
 */
function sourcesByName(
  { host }: RootOptions,
  files: SourceFiles,
  sources: FilesByName,
  entry: ManifestEntry,
): readonly SourceFile[] {
  const dir = resolvePath(host.workingDirectory(), entry.dir);
  const output = resolvePath(host.workingDirectory(), entry.path);
  const owner = {
    dir,
    name: manifestAt(host, dir)?.["name"],
    holds: (file: string) => ofPackage(host, dir, file),
  };
  return sourcesNamed(owner, output, sources).flatMap((file) => files.byName.get(file) ?? []);
}

/**
 * The program files a manifest target no program holds reaches: the target is a file
 * read as a configuration file outside the program is, and each file of the chain it
 * starts loads the program files its relative specifiers name, read through the emit
 * mapping, as a command's shim loads the compiled entry it runs.
 */
function throughOutside(
  options: RootOptions,
  targetRoot: string,
  files: SourceFiles,
  entry: ManifestEntry,
): readonly SourceFile[] {
  const cwd = options.host.workingDirectory();
  const path = resolvePath(cwd, entry.path);
  if (
    options.parse === undefined ||
    options.runFiles?.has(path) === true ||
    options.host.kindOf(path) !== "file"
  ) {
    return [];
  }
  const chain = outsideChain(options.host, targetRoot, files, options.parse, [
    { path, manifestDir: resolvePath(cwd, entry.dir) },
  ]);
  const found = new Map<string, SourceFile>();
  for (const { file } of chain) {
    for (const specifier of relativeSpecifiers(file)) {
      for (const named of filesNamedBy(files, dirnamePath(file.fileName), specifier)) {
        found.set(named.fileName, named);
      }
    }
  }
  return [...found.values()];
}

/**
 * Per package, the own files the words of its held texts name, as `spelledFiles` reads them,
 * but those a root enters with all they export: a command can use no more of such a file than
 * the root keeps live. A manifest's are its entries' held texts, and the target root's package
 * has the workflow steps, git hooks and makefile recipes beside its own, with the values of
 * each file they are read from. A package is listed too where a word that may write the file
 * a command runs writes no path text.
 */
function scriptHolds(
  entries: readonly ManifestEntry[],
  files: SourceFiles,
  entered: readonly Entered[],
  host: Host,
  targetRoot: string,
  workflows: Workflows,
): readonly HeldScripts[] {
  const rooted = new Set(
    entered.filter((one) => one.exports && one.names === undefined).map((one) => one.file.fileName),
  );
  const spelled = [...files.byName.values()]
    .filter((file) => !rooted.has(file.fileName))
    .map((file) => ({ file, paths: [file.fileName, ...files.writtenAs(file)] }));
  const cwd = host.workingDirectory();
  const root = resolvePath(cwd, targetRoot);
  const commands = new Map<string, HeldText[]>([[root, [...workflows.held]]]);
  for (const entry of entries) {
    if (entry.held !== undefined) {
      const dir = resolvePath(cwd, entry.dir);
      commands.set(dir, [...(commands.get(dir) ?? []), ...entry.held]);
    }
  }
  const held: HeldScripts[] = [];
  for (const [dir, texts] of commands) {
    const named = spelledFiles(heldWords(texts), dir, root, spelled);
    if (named.files.length > 0 || named.unwritten) {
      const paths = named.files.map(
        (file) => relativePath(targetRoot, file.fileName) ?? file.fileName,
      );
      held.push({ dir, files: paths, unwritten: named.unwritten });
    }
  }
  return held;
}

/** One file a source enters, with the export names it roots where it roots only some. */
interface Entered {
  readonly file: SourceFile;
  readonly kind: RootKind;
  readonly source: string;
  readonly exports: boolean;
  readonly names?: readonly string[];
}

/** One manifest entry, and whether a consumer outside the target reaches what it names. */
interface PackageEntry {
  readonly entry: ManifestEntry;
  readonly publishes: boolean;
}

/** The target's manifest entries, then those of its other packages. */
function packageEntries(options: RootOptions): readonly PackageEntry[] {
  return [
    ...options.manifest.entries.map((entry) => ({
      entry,
      publishes:
        options.publishedAPI &&
        entry.published &&
        (options.manifest.declaresExports ? entry.member.startsWith("exports") : true),
    })),
    ...(options.otherPackages ?? []).map((entry) => ({
      entry,
      publishes:
        entry.published &&
        (options.publishedAPI || options.publishedMembers?.has(entry.dir) === true),
    })),
  ];
}

/**
 * The program files one manifest entry names, read once per entry: its path, else its
 * output's source, else a rooted file of `readBackTo` by name, else the chain it starts
 * outside every program, else the source its name tells.
 */
function entryFileReader(
  options: RootOptions,
  targetRoot: string,
  files: SourceFiles,
  readBackTo: readonly SourceFile[],
): (entry: ManifestEntry) => readonly SourceFile[] {
  const read = new Map<ManifestEntry, readonly SourceFile[]>();
  let sources: FilesByName | undefined;
  const allByName = (): FilesByName => {
    const all = new Set([...files.byName.keys(), ...(options.runFiles ?? [])]);
    options.sources.testFiles.forEach((file) => all.delete(file));
    return filesByName(all);
  };
  const readEntry = (entry: ManifestEntry): readonly SourceFile[] => {
    const named = files.named(entry.path);
    if (named.length > 0 || entry.role === "script") {
      return named;
    }
    const cwd = options.host.workingDirectory();
    const shipped = files.namedAsOutput(resolvePath(cwd, entry.dir), resolvePath(cwd, entry.path));
    if (shipped.length > 0) {
      return shipped;
    }
    const byName = readBackByName(options.host, entry, readBackTo);
    if (byName.length > 0) {
      return byName;
    }
    const through = throughOutside(options, targetRoot, files, entry);
    return through.length > 0
      ? through
      : sourcesByName(options, files, (sources ??= allByName()), entry);
  };
  return (entry) => {
    const known = read.get(entry) ?? readEntry(entry);
    read.set(entry, known);
    return known;
  };
}

/** The files `ts.entry_files` names, each with the pattern that names it. */
function patternedFiles(
  files: SourceFiles,
  patterns: readonly string[],
): readonly { file: SourceFile; pattern: string }[] {
  const patterned: { file: SourceFile; pattern: string }[] = [];
  for (const pattern of patterns) {
    const expression = globExpression(pattern);
    for (const [path, file] of files.byPath) {
      if (expression.test(path)) {
        patterned.push({ file, pattern });
      }
    }
  }
  return patterned;
}

/** An entry whose extension no source is compiled to: a stylesheet or the manifest itself. */
const ASSET = /(?<!\.[cm]?[jt]sx?)(?<=\.[^./*]+)$/u;

/**
 * What of its package one manifest entry is a build of: the subpath an `exports` member is
 * written under, the package itself for the members before `exports`, or its own command. The
 * targets of one are builds of one source for several conditions.
 */
function surfaceOf({ dir, member, role }: ManifestEntry): string {
  const subpath = /exports\["(?<subpath>\.[^"]*)"\]/u.exec(member)?.groups?.["subpath"];
  return `${dir}\u0000${subpath ?? (role === "run" || member.includes("browser[") ? member : ".")}`;
}

/**
 * The files every root source enters, in the order manifest entries, entry-file patterns,
 * entry sources; the files whose exports a consumer outside the target reaches; and the
 * entries of code that name no file, even read back by name to another entered file, where no
 * other build of the same {@link surfaceOf} names one.
 */
function enteredFiles(
  options: RootOptions,
  targetRoot: string,
  files: SourceFiles,
  entries: readonly PackageEntry[],
): {
  entered: readonly Entered[];
  published: readonly SourceFile[];
  unmappedEntries: readonly ManifestEntry[];
} {
  const points = options.sources.entered;
  const scripted = entries.flatMap(({ entry }) =>
    entry.role === "script" && entry.held === undefined ? files.named(entry.path) : [],
  );
  const entryFiles = entryFileReader(options, targetRoot, files, [
    ...scripted,
    ...points.filter((point) => READ_BACK_RULES.has(point.rule)).map((point) => point.file),
  ]);
  const published = entries.flatMap(({ entry, publishes }) => (publishes ? entryFiles(entry) : []));
  if (options.publishedAPI) {
    // A library's bundle hands what its entry exports to every program that loads it.
    published.push(
      ...points.filter((point) => point.rule === "bundler-entry").map((point) => point.file),
    );
  }
  const publishedNames = new Set(published.map((file) => file.fileName));
  const patterned = patternedFiles(files, options.entryFiles);
  const entered: Entered[] = [];
  const unmapped: ManifestEntry[] = [];
  const sourced = new Set<string>();
  const mapped = patterned.map(({ file }) => file);
  for (const { entry } of entries) {
    if (entry.held !== undefined) {
      continue;
    }
    const named = entryFiles(entry);
    if (entry.role !== "script" && !ASSET.test(entry.path)) {
      if (named.length > 0) {
        sourced.add(surfaceOf(entry));
      } else {
        unmapped.push(entry);
      }
    }
    mapped.push(...named);
    for (const file of named) {
      const kind = ENTRY_KINDS[entry.role];
      entered.push({
        file,
        kind,
        source: entry.member,
        exports: !publishedNames.has(file.fileName),
      });
    }
  }
  for (const { file, pattern } of patterned) {
    entered.push({ file, kind: "entry-file", source: pattern, exports: true });
  }
  for (const point of points) {
    entered.push({
      file: point.file,
      kind: point.rule,
      source: point.source,
      exports: point.exports,
      ...(point.names === undefined ? {} : { names: point.names }),
    });
  }
  return {
    entered,
    published,
    unmappedEntries: unmapped.filter(
      (entry) =>
        !sourced.has(surfaceOf(entry)) && readBackByName(options.host, entry, mapped).length === 0,
    ),
  };
}

/** Every declaration and container of a `typeof import(...)` global, with the type's text. */
function typeQueryRoots(
  files: SourceFiles,
  declared: Inventory["declarations"],
  add: (id: string, kind: RootKind, source: string) => void,
): void {
  for (const file of files.byPath.values()) {
    for (const alias of typeQueryAliases(file)) {
      const source = alias.type.getText().replace(/\s+/gu, " ");
      for (const node of [alias.declaration, ...alias.containers]) {
        const id = declared.get(nodeKey(file, node));
        if (id !== undefined) {
          add(id, "type-query-alias", source);
        }
      }
    }
  }
}

/** The roots in the order {@link Roots.liveUnderReachability} states. */
function orderedRoots(found: Iterable<Root>, held: Inventory): readonly Root[] {
  const sites = new Map(held.symbols.map((symbol) => [symbol.id, symbol.position]));
  return [...found].sort((a, b) => {
    const left = sites.get(a.id);
    const right = sites.get(b.id);
    const site = left === undefined || right === undefined ? 0 : byPosition(left, right);
    return site || bytewise(a.kind, b.kind) || bytewise(a.source, b.source);
  });
}

/**
 * The roots one project holds, and every configured string that named nothing in it. A
 * file a manifest member, an entry-file pattern or a tool's configuration names is a root
 * with each name of its export table and every re-export link to what it carries; in a
 * library, the published API alone roots what a published file exports. A test file is a
 * root by itself, and so is each declaration a type error's skip keeps and each global
 * interface merging into one declared outside the project.
 */
export function rootSet<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  targetRoot: string,
  options: RootOptions,
): Roots {
  const files = sourceFilesOf(project, targetRoot);
  const fileIds = new Map<string, string>();
  for (const file of files.byName.values()) {
    const id = held.declarations.get(nodeKey(file, file));
    if (id !== undefined) {
      fileIds.set(file.fileName, id);
    }
  }
  const found = new Map<string, Root>();
  const add = (id: string, kind: RootKind, source: string): void => {
    found.set([id, kind, source].join("\u0000"), { id, kind, source });
  };

  const entries = packageEntries(options);
  const { entered, published, unmappedEntries } = enteredFiles(options, targetRoot, files, entries);
  const heldScripts = scriptHolds(
    entries.map(({ entry }) => entry),
    files,
    entered,
    options.host,
    targetRoot,
    options.sources.workflows,
  );
  const heldFiles = [...new Set(heldScripts.flatMap((one) => one.files))].flatMap(
    (path) => files.byPath.get(path) ?? [],
  );
  typeQueryRoots(files, held.declarations, add);

  const { tables: exportsOf, named } = exportTables(project, held, [
    ...entered.filter((entry) => entry.exports).map((entry) => entry.file),
    ...published,
    ...heldFiles,
  ]);
  const handedOut = new Set<string>();
  const publishedNames = new Set(published.map((file) => file.fileName));
  // A test file hands out only what its runner calls, as test reach, whatever entry list names it.
  const testNames = new Set(
    entered.filter((entry) => entry.kind === "test-runner").map((entry) => entry.file.fileName),
  );
  for (const entry of entered) {
    const id = fileIds.get(entry.file.fileName);
    if (id === undefined) {
      continue;
    }
    add(id, entry.kind, entry.source);
    if (entry.exports) {
      const byName = named.get(entry.file.fileName);
      const exported =
        entry.names === undefined || byName === undefined
          ? (exportsOf.get(entry.file.fileName) ?? [])
          : entry.names.flatMap((name) => byName.get(name) ?? []);
      for (const one of exported) {
        add(one, entry.kind, entry.source);
        if (
          entersByExports(entry.kind) &&
          !publishedNames.has(entry.file.fileName) &&
          !testNames.has(entry.file.fileName)
        ) {
          handedOut.add(one);
        }
      }
    }
  }
  // The code loading an entry file may name any member of what its exports hold
  // (references-ts.43); an enum's members are no such names.
  const reach = handedOut.size > 0 ? reachedTypes(project, held, files.byPath, [...handedOut]) : [];
  const enumMembers = new Set(
    held.symbols.filter((one) => one.kind === "enum-member").map((one) => one.id),
  );
  for (const id of reach) {
    if (!handedOut.has(id) && !enumMembers.has(id)) {
      add(id, "entry-reach", "");
    }
  }
  const tested = testReach(project, held, files, entered, fileIds).filter(
    (id) => !enumMembers.has(id),
  );

  const tagged = releaseTagged(held, files).filter(
    (id) =>
      options.publishedAPI || inPublishedMember(held, id, targetRoot, options.publishedMembers),
  );
  const api =
    published.length > 0 || tagged.length > 0
      ? publishedAPI(project, published, exportsOf, held, files.byPath, tagged)
      : [];
  for (const id of api) {
    add(id, "published-api", "");
  }

  for (const id of skippedRoots(project, held, options.skips)) {
    add(id, "type-error", "");
  }
  for (const id of mergedOutsideInterfaces(project, held, files).kept) {
    add(id, "global-augmentation", "");
  }

  return {
    liveUnderReachability: orderedRoots(found.values(), held),
    reachedByTests: orderedRoots(
      tested.map((id) => ({ id, kind: "test-reach", source: "" })),
      held,
    ),
    // A command runs a held file and may read any export of it, so the file, which reaches its
    // top level, and its exports are held; a declaration neither reaches is still dead.
    commandHeld: heldFiles.flatMap((file) => {
      const id = fileIds.get(file.fileName);
      return [...(id === undefined ? [] : [id]), ...(exportsOf.get(file.fileName) ?? [])];
    }),
    unmappedEntries,
    heldScripts,
  };
}

/**
 * What the types of each test file's runner-called export reach, the exports themselves
 * excluded: a test file hands out only the exports its runner calls (references-ts.43).
 */
function testReach<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  files: SourceFiles,
  entered: readonly Entered[],
  fileIds: ReadonlyMap<string, string>,
): readonly string[] {
  const tests = entered.filter((entry) => entry.kind === "test-runner").map((one) => one.file);
  if (tests.length === 0) {
    return [];
  }
  const { tables } = exportTables(project, held, tests);
  const owners = new Set(tests.flatMap((file) => fileIds.get(file.fileName) ?? []));
  const called = new Set(
    held.symbols
      .filter(
        (symbol) =>
          owners.has(symbol.parent) &&
          runnerCalls(symbol) &&
          tests.some((file) => tables.get(file.fileName)?.includes(symbol.id) === true),
      )
      .map((symbol) => symbol.id),
  );
  if (called.size === 0) {
    return [];
  }
  return reachedTypes(project, held, files.byPath, [...called]).filter((id) => !called.has(id));
}

/**
 * Every declaration each file's module exports, by the file's name: the declaration
 * each name of the export table is, and every link of a re-export's chain. A name
 * whose declaration is outside the project's own files names nothing here. One batch
 * resolves every file to its module and one request per module reads its export
 * table, star re-exports resolved into it. A file that is no module exports nothing.
 */
function exportTables<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  wanted: readonly SourceFile[],
): {
  readonly tables: ReadonlyMap<string, readonly string[]>;
  /** Per module, the declarations each export name reaches. */
  readonly named: ReadonlyMap<string, ReadonlyMap<string, readonly string[]>>;
} {
  const unique = [...new Map(wanted.map((file) => [file.fileName, file])).values()];
  const tables = new Map<string, readonly string[]>();
  const named = new Map<string, Map<string, string[]>>();
  if (unique.length === 0) {
    return { tables, named };
  }
  const modules = project.symbolsAt(unique.map((file) => project.handle(file)));
  const chains = aliasChains(project, held);

  unique.forEach((file, index) => {
    const module = modules[index];
    if (module === undefined) {
      tables.set(file.fileName, []);
      return;
    }
    const ids = new Set<string>();
    const byName = new Map<string, string[]>();
    for (const exported of project.queries.exportsOfModule(module)) {
      for (const target of chains.chainOf(exported)) {
        ids.add(target.id);
        byName.set(exported.name, [...(byName.get(exported.name) ?? []), target.id]);
      }
    }
    tables.set(file.fileName, [...ids]);
    named.set(file.fileName, byName);
  });
  return { tables, named };
}

/**
 * The directory a test runner reads a manual mock from, whose exports it puts in place of
 * the module's: https://jestjs.io/docs/manual-mocks
 */
const MANUAL_MOCKS = "__mocks__";

/** How a test of types is named: https://vitest.dev/config/typecheck */
const TYPE_TEST = /\.(?:test|spec)-d\.[cm]?[jt]sx?$/u;

/** The directory tsd reads tests of types from: https://github.com/tsdjs/tsd#test-directory */
const TYPE_TESTS = "test-d";

/**
 * Whether one symbol is in a test of types, which the compiler alone runs, so a declaration
 * there is a check whether or not anything names it (tests.4).
 */
export function typeTest(symbol: InventorySymbol): boolean {
  const { path } = symbol.position;
  return TYPE_TEST.test(path) || path.split("/").includes(TYPE_TESTS);
}

/** Whether a test runner calls or reads one export of a test file: a function, or any export of a manual mock. */
export function runnerCalls(symbol: InventorySymbol): boolean {
  return symbol.kind === "function" || symbol.position.path.split("/").includes(MANUAL_MOCKS);
}
