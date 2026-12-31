/**
 * The dependencies the target's manifest and its workspace members' manifests declare, and what the
 * projects' own files need from outside the target. A file needs a package it imports, re-exports
 * from, augments, references the types of or asks the runtime to resolve, by name or through the
 * file the specifier resolves to; a compiler configuration needs one it names, and a configuration
 * file a tool loads needs each dependency its strings spell. A package one dependency pulls in for
 * itself is that dependency's need, not the target's.
 */

import {
  isCallExpression,
  isExportDeclaration,
  isExpressionStatement,
  isExternalModuleReference,
  isIdentifier,
  isImportDeclaration,
  isImportEqualsDeclaration,
  isMetaProperty,
  isNamespaceExport,
  isPropertyAccessExpression,
  isPropertyAssignment,
  isShorthandPropertyAssignment,
  isStringLiteral,
  isNoSubstitutionTemplateLiteral,
  isTemplateExpression,
  SyntaxKind,
  type Identifier,
  type Node,
  type SourceFile,
} from "@typescript/native/ast";
import { amdLoadOf, amdPlatform } from "./amd.ts";
import { automaticTypes, type AutomaticTypes } from "./automatic-types.ts";
import {
  declaredIn as declaredBeside,
  dependenciesNamed,
  moduleStrings,
  outsideChain,
  type ConfigurationFiles,
  type OutsideModule,
  type ParseFile,
} from "./entries/configuration-files.ts";
import { filesBelow } from "./fs/tree.ts";
import type { Host } from "./host.ts";
import { declarationBindings } from "./import-bindings.ts";
import { nodeKey, type Inventory } from "./inventory.ts";
import { packageScope } from "./load/package-scope.ts";
import {
  ancestors,
  cannotStartPackageName,
  dirnamePath,
  joinPath,
  relativePath,
  resolvePath,
} from "./paths.ts";
import type { DependencySection, Module } from "./ref.ts";
import type { SpanPosition } from "./position.ts";
import { inWithBody } from "./namespace-objects.ts";
import type { Handle, ProjectView } from "./session.ts";
import { sourceFilesOf, type SourceFiles } from "./source-files.ts";
import { configurationChain, loadsUnnamed, moduleKeys, toolTexts } from "./tool-configuration.ts";
import { manifestCommands, nodemonTexts } from "./roots/manifest.ts";
import { writtenName } from "./platform-calls.ts";
import { callsPlatform } from "./platform-symbols.ts";
import { arrayLiteralOf, objectLiteralOf, parenthesesRemoved } from "./unwrap.ts";
import { UsageError } from "./usage.ts";
import type { Workflows } from "./entries/workflow-steps.ts";
import {
  pathsNamed,
  preloadedPackages,
  readCommands,
  type CommandReading,
} from "./commands/read.ts";
import { heldNames } from "./text/named-files.ts";
import { bytewise } from "./text/compare.ts";
import { isRecord } from "./json-document.ts";
import { inInstalledPackages, INSTALLED_PACKAGES, MANIFEST, readDocument } from "./fs/manifest.ts";
import { canonicalDeclarations } from "./canonical-order.ts";

const MODULES_SEGMENT = `/${INSTALLED_PACKAGES}/`;
const TYPES_SCOPE = "@types/";

/** A path a command names that is a JavaScript file's. */
const SCRIPT_FILE = /\.(?:js|mjs|cjs)$/u;

/** The manifest sections a dependency is declared in, each by the selector its reference spells. */
const SECTIONS: readonly (readonly [string, DependencySection])[] = [
  ["dependencies", "dependency"],
  ["devDependencies", "dev-dependency"],
  ["peerDependencies", "peer-dependency"],
];

/** The owner of a use no declaration of the inventory holds: a configuration's. */
const PROJECT_OWNER = "";

/** One dependency a manifest the run reads declares. */
interface DeclaredDependency {
  readonly name: string;
  readonly section: DependencySection;
  /** Where the manifest writes the dependency's key, below the target root. */
  readonly position: SpanPosition;
  /** The scope the dependency's reference is written in: its manifest's. */
  readonly manifest: Module;
}

/** What a configuration's own reading needs: packages no deletion of a declaration removes. */
export function configurationNeeds(packages: readonly string[]): ProjectNeeds {
  return {
    uses: new Map([[PROJECT_OWNER, new Set(packages)]]),
    at: new Map([[ANYWHERE, new Map(packages.map((one) => [one, new Set([PROJECT_OWNER])]))]]),
  };
}

/** The key of {@link ProjectNeeds.at} for a use no file of the target governs. */
const ANYWHERE = "";

/** What the installed copy of one declared dependency states about itself. */
interface InstalledDependency {
  /** The commands its manifest's `bin` declares, by name. */
  readonly commands: readonly string[];
  /** The packages its manifest's `peerDependencies` names, optional ones included. */
  readonly peers: readonly string[];
  /** Whether it declares its own types. */
  readonly typed: boolean;
  /** Whether a build of a native app links it for being installed. */
  readonly linked: boolean;
}

/** What one project's own files and configuration need from outside the target. */
export interface ProjectNeeds {
  /**
   * Per declaration of the inventory, the packages the uses written inside it name; a
   * use is held by the innermost declaration around it. The empty key holds what the
   * compiler configuration names, which no deletion removes.
   */
  readonly uses: ReadonlyMap<string, ReadonlySet<string>>;
  /**
   * Per absolute path of the file a use is written in, the packages it names, which a
   * dependency of the nearest manifest at or above that file declaring the name serves,
   * each with the owners {@link uses} holds it by; an import whose bindings nothing in the
   * file uses holds its package by none. The empty key holds the uses no one file holds,
   * which every manifest's dependency of that name serves.
   */
  readonly at: ReadonlyMap<string, ReadonlyMap<string, ReadonlySet<string>>>;
  /** Per absolute path of a file, each declared dependency its text holds in quotation marks. */
  readonly quoted?: ReadonlyMap<string, ReadonlySet<string>>;
}

/** The run's dependency evidence. */
export interface Dependencies {
  /** Every declared dependency, manifest by manifest, in the order each writes them. */
  readonly declared: readonly DeclaredDependency[];
  /**
   * The declared dependencies, by {@link declarationKey}, a use written at or below their
   * manifest's directory needs, and each declared peer of a needed one.
   */
  readonly needed: ReadonlySet<string>;
  /**
   * The declared dependencies whose command a script entry of the manifest declaring them,
   * or a workflow step of the target, runs, each by {@link declarationKey}.
   */
  readonly ran: ReadonlySet<string>;
  /**
   * The declared dependencies, by {@link declarationKey}, that the text of a tool's
   * configuration beside their manifest names, by name or by command, or that a declared tool
   * loads unnamed ({@link loadsUnnamed}), and what such a one brings along: nothing says
   * whether the tool does, so one nothing needs is `possible`.
   */
  readonly mentioned: ReadonlySet<string>;
  /**
   * The manifests, by their path below the target root, whose directory holds source only
   * in configurations the run could not build, so a dependency they declare that nothing
   * needs is reported at `possible`.
   */
  readonly unbuilt: ReadonlySet<string>;
  /**
   * The needed declared dependencies, by {@link declarationKey}, each with the owners
   * {@link ProjectNeeds.uses} holds its uses by, sorted bytewise: none that a command runs,
   * that an import none of whose bindings is used
   * names, or that a dependency so needed names as a peer.
   */
  readonly heldBy: ReadonlyMap<string, readonly string[]>;
  /**
   * Per declaration, the declared dependencies whose last use in the target is written
   * inside it, sorted bytewise; a declaration holding no last use has no entry.
   */
  readonly lastUses: ReadonlyMap<string, readonly string[]>;
  /**
   * Per file, by its path below the target root, the declared dependencies whose every use
   * in the target is written in it, sorted bytewise, which deleting the file removes.
   */
  readonly fileLastUses: ReadonlyMap<string, readonly string[]>;
}

/**
 * The package a bare module specifier names: its first segment, or its first two
 * where it starts with a scope. A relative, absolute or scheme-prefixed specifier and
 * a subpath import name no package.
 */
export function packageOfSpecifier(specifier: string): string | undefined {
  if (/^[./#]/u.test(specifier) || /^[^/]*:/u.test(specifier)) {
    return undefined;
  }
  const segments = specifier.split("/");
  const [first, second] = segments;
  if (first === undefined || first === "") {
    return undefined;
  }
  if (!first.startsWith("@")) {
    return first;
  }
  return second === undefined || second === "" || first === "@" ? undefined : `${first}/${second}`;
}

/** The package an installed file belongs to, read below the last dependency directory of its path. */
export function packageOfPath(path: string): string | undefined {
  const at = path.lastIndexOf(MODULES_SEGMENT);
  return at < 0 ? undefined : packageOfSpecifier(path.slice(at + MODULES_SEGMENT.length));
}

/** The type package of one package: https://www.typescriptlang.org/tsconfig/#types */
function typePackageOf(name: string): string {
  return TYPES_SCOPE + (name.startsWith("@") ? name.slice(1).replace("/", "__") : name);
}

/**
 * The packages a type reference names: the type package the compiler reads for it
 * where the program holds a file of one, else the package of that name, else both.
 */
function typePackages(name: string, programPackages: ReadonlySet<string>): readonly string[] {
  const named = packageOfSpecifier(name);
  if (named === undefined) {
    return [];
  }
  if (named.startsWith(TYPES_SCOPE)) {
    return [named];
  }
  const typed = typePackageOf(named);
  for (const candidate of [typed, named]) {
    if (programPackages.has(candidate)) {
      return [candidate];
    }
  }
  return [typed, named];
}

/** The text of one file, or none where it cannot be read. */
function textOf(host: Host, path: string): string {
  try {
    return host.readFile(path);
  } catch {
    return "";
  }
}

/**
 * The strings the `extends` member of one compiler configuration file holds, read as the
 * compiler reads the file, comments and trailing commas allowed; none where it cannot be read.
 */
function extendsOf(host: Host, path: string, parse: ParseFile): readonly string[] {
  const [statement] = parse(path, textOf(host, path)).statements;
  const document =
    statement !== undefined && isExpressionStatement(statement) ? statement.expression : undefined;
  const object = objectLiteralOf(document);
  if (object === undefined) {
    return [];
  }
  const value = object.properties
    .filter(isPropertyAssignment)
    .findLast(
      (property) => isLiteralText(property.name) && property.name.text === "extends",
    )?.initializer;
  const entries = arrayLiteralOf(value)?.elements ?? [value];
  return entries.flatMap((entry) =>
    entry !== undefined && isLiteralText(entry) ? [entry.text] : [],
  );
}

/**
 * The packages the compiler configuration of one project names: its type packages,
 * its JSX import source, the helper library it imports, its plugins, every package a
 * configuration file it extends through is read from, and every one such a file names a
 * path into.
 */
function configurationPackages(
  host: Host,
  configFile: string,
  options: Readonly<Record<string, unknown>>,
  programPackages: ReadonlySet<string>,
  parse: ParseFile,
): Set<string> {
  const found = new Set<string>();
  const add = (name: unknown): void => {
    const named = typeof name === "string" ? packageOfSpecifier(name) : undefined;
    if (named !== undefined) {
      found.add(named);
    }
  };
  const types = options["types"];
  if (Array.isArray(types)) {
    for (const name of types) {
      if (typeof name === "string") {
        typePackages(name, programPackages).forEach((one) => found.add(one));
      }
    }
  }
  add(options["jsxImportSource"]);
  if (options["importHelpers"] === true) {
    found.add("tslib");
  }
  const plugins = options["plugins"];
  if (Array.isArray(plugins)) {
    for (const plugin of plugins) {
      add(isRecord(plugin) ? plugin["name"] : undefined);
    }
  }

  // A local `extends` is followed, because that file is the project's configuration
  // too; a package's configuration is that package's.
  const seen = new Set<string>();
  const pending = [configFile];
  for (let file = pending.pop(); file !== undefined; file = pending.pop()) {
    if (seen.has(file)) {
      continue;
    }
    seen.add(file);
    namesIn(textOf(host, file)).loaded.forEach(add);
    for (const entry of extendsOf(host, file, parse)) {
      if (cannotStartPackageName(entry)) {
        const local = resolvePath(dirnamePath(file), entry);
        pending.push(local.endsWith(".json") ? local : `${local}.json`);
      } else {
        add(entry);
      }
    }
  }
  return found;
}

/** A node that carries its own text: a name, or a literal module specifier. */
type Texted = Node & { readonly text: string };

/** Whether one node is a string the source writes literally, which a module specifier is. */
function isLiteralText(node: Node): node is Texted {
  return isStringLiteral(node) || isNoSubstitutionTemplateLiteral(node);
}

/** The import declaration one module specifier is written in, if it is an import's. */
function importOf(specifier: Node): Node | undefined {
  const parent = specifier.parent as Node | undefined;
  if (parent !== undefined && isExternalModuleReference(parent)) {
    return parent.parent;
  }
  return parent;
}

/** The local names one import declaration binds. */
function bindingsOf(node: Node | undefined): readonly Texted[] {
  return node !== undefined && (isImportDeclaration(node) || isImportEqualsDeclaration(node))
    ? declarationBindings(node).map((binding) => binding.name)
    : [];
}

/**
 * Every package one project needs, and which declaration each use is written in.
 * One local walk and one batched resolution per file: a use of an import binding is
 * an identifier resolving to the binding's own symbol, so a local declaration that
 * shadows the name is not one. A string of a configuration file, as the entry sources
 * read them in `configuration`, uses each dependency the manifest beside the file, or
 * one above it, declares that it spells.
 */
export function projectNeeds<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  host: Host,
  targetRoot: string,
  parse: ParseFile,
  configuration: ConfigurationFiles,
  workflows: Workflows,
): ProjectNeeds {
  const programPackages = new Set<string>();
  for (const name of project.program.getSourceFileNames()) {
    const named = packageOfPath(name);
    if (named !== undefined) {
      programPackages.add(named);
    }
  }
  const root = resolvePath(host.workingDirectory(), targetRoot);
  const above = new Map<string, readonly string[]>();
  /** The dependencies the manifests in a directory and above it, up to the target root, declare. */
  const declaredFrom = (dir: string): readonly string[] => {
    let names = above.get(dir);
    if (names === undefined) {
      names = [...new Set(ancestors(dir, root).flatMap((one) => declaredBeside(host, one)))];
      above.set(dir, names);
    }
    return names;
  };
  const configDir = dirnamePath(project.configFile);
  const aliased = typeAliasesFrom(host, configDir, root).filter(
    ([, name]) => !declaredFrom(configDir).includes(name),
  );
  const options = project.program.getCompilerOptions() as Readonly<Record<string, unknown>>;
  const packages = configurationPackages(host, project.configFile, options, programPackages, parse);
  const automatic = automaticTypes(host, project.configFile, options, parse);
  const uses = new Map<string, Set<string>>();
  const at = new Map<string, Map<string, Set<string>>>();
  const use = (owners: readonly string[], packages: Iterable<string>, path: string): void => {
    const named = new Set(packages);
    // No import spells a type package, and the path of its files may spell the installed name.
    aliased.filter(([, name]) => named.has(name)).forEach(([alias]) => named.add(alias));
    for (const one of named) {
      const inFile = at.get(path) ?? new Map<string, Set<string>>();
      at.set(path, inFile);
      const holders = inFile.get(one) ?? new Set<string>();
      inFile.set(one, holders);
      for (const owner of owners) {
        holders.add(owner);
        let set = uses.get(owner);
        if (set === undefined) {
          set = new Set();
          uses.set(owner, set);
        }
        set.add(one);
      }
    }
  };
  use([PROJECT_OWNER], packages, project.configFile);

  const quoted = new Map<string, ReadonlySet<string>>();
  for (const file of project.ownSourceFiles()) {
    const declared = new Set(declaredFrom(dirnamePath(file.fileName)));
    const names = Object.values(namesIn(file.text)).flat();
    quoted.set(file.fileName, new Set(names.filter((one) => declared.has(one))));
    const inFile = (owners: readonly string[], named: Iterable<string>): void => {
      use(owners, named, file.fileName);
    };
    fileNeeds(project, held, file, { programPackages, automatic }, inFile);
    for (const { node, head } of computedLoads(file)) {
      inFile(
        ownersOf(file, held, node),
        [...declared].filter((name) => name.startsWith(head)),
      );
    }
  }

  const files = sourceFilesOf(project, targetRoot);
  for (const { file, manifestDir } of configurationChain(files, configuration.modules)) {
    const names = declaredFrom(manifestDir);
    const manifest = joinPath(manifestDir, MANIFEST);
    for (const { node, text } of moduleKeys(file)) {
      use(ownersOf(file, held, node), names.includes(text) ? [text] : [], manifest);
    }
    for (const { node, text } of moduleStrings(file)) {
      use(ownersOf(file, held, node), dependenciesNamed(text, names), manifest);
    }
  }
  for (const { strings, manifestDirs } of configuration.documents) {
    for (const manifestDir of manifestDirs) {
      const names = declaredFrom(manifestDir);
      for (const text of strings) {
        use([PROJECT_OWNER], dependenciesNamed(text, names), joinPath(manifestDir, MANIFEST));
      }
    }
  }
  const ranFiles: readonly OutsideModule[] = outsideChain(
    host,
    targetRoot,
    files,
    parse,
    scriptRunFiles(host, targetRoot, files, workflows),
  );
  for (const { file, manifestDirs } of [...configuration.outside, ...ranFiles]) {
    for (const manifestDir of manifestDirs) {
      const names = declaredFrom(manifestDir);
      for (const { text } of moduleStrings(file)) {
        use([PROJECT_OWNER], dependenciesNamed(text, names), joinPath(manifestDir, MANIFEST));
      }
      for (const { text } of moduleKeys(file)) {
        use([PROJECT_OWNER], names.includes(text) ? [text] : [], joinPath(manifestDir, MANIFEST));
      }
    }
  }
  return { uses, at, quoted };
}

/**
 * Each type package the manifests in a directory and above it, up to `root`, declare under a
 * name of their own, with the package it installs:
 * https://docs.npmjs.com/cli/v11/using-npm/package-spec#aliases
 */
function typeAliasesFrom(
  host: Host,
  dir: string,
  root: string,
): readonly (readonly [alias: string, name: string])[] {
  return ancestors(dir, root).flatMap((one) => {
    const manifest = readDocument(host, joinPath(one, MANIFEST))?.value;
    return SECTIONS.flatMap(([member]) => {
      const section = isRecord(manifest) ? manifest[member] : undefined;
      return Object.entries(isRecord(section) ? section : {}).flatMap(([alias, wanted]) =>
        typeof wanted === "string" && wanted.startsWith(`npm:${TYPES_SCOPE}`)
          ? [[alias, wanted.slice("npm:".length).replace(/(?<=.)@[^@/]*$/u, "")] as const]
          : [],
      );
    });
  });
}

/** A document that loads packages by its scripts or its style rules, and is no module. */
const STYLED = /\.(?:html|css|scss|sass|less|pcss|postcss|styl|vue|svelte|astro)$/u;

/** A package's name as a specifier or a path writes it. */
const PACKAGE_NAME = String.raw`(?:@[\w.~-]+\/)?[\w.~-]+`;

/**
 * A package a text loads, by an import, a stylesheet's rule that loads a file or a path into the
 * installed package, or quotes: https://sass-lang.com/documentation/at-rules/use/#pkg-urls,
 * https://tailwindcss.com/docs/functions-and-directives
 */
const NAMED_PACKAGE = new RegExp(
  String.raw`(?:(?:\b(?:from|import|require)\s*\(?\s*\\?["'\x60]|@(?:import|use|forward|plugin|reference)\s+(?:url\(\s*)?["'](?:~|pkg:)?|\bnode_modules\/)(?<loaded>${PACKAGE_NAME})|["'\x60](?!node_modules\/)(?<quoted>${PACKAGE_NAME}))(?=["'\x60/\\])`,
  "gu",
);

/**
 * The package names one text holds: those it loads and those it quotes otherwise. Text that is
 * evaluated or written into a file, and a load by a name the code computes, need a package
 * though no import names it, but a quoted plain word, as `ws` is, is no such name.
 */
function namesIn(text: string): {
  readonly loaded: readonly string[];
  readonly quoted: readonly string[];
} {
  const groups = [...text.matchAll(NAMED_PACKAGE)].map(({ groups }) => groups);
  return {
    loaded: groups.flatMap((group) => group?.["loaded"] ?? []),
    quoted: groups.flatMap((group) => group?.["quoted"] ?? []).filter((one) => /[@/-]/u.test(one)),
  };
}

/**
 * The JavaScript files no program holds that a command string of a manifest at or above one of
 * the project's files runs or names, each with the directory of that manifest, and those a
 * workflow step or git hook names, with the target root's: a path `pathsNamed` reads, below the
 * target root and in no `node_modules`.
 */
function scriptRunFiles(
  host: Host,
  targetRoot: string,
  files: SourceFiles,
  workflows: Workflows,
): readonly { readonly path: string; readonly manifestDir: string }[] {
  const root = resolvePath(host.workingDirectory(), targetRoot);
  const dirs = new Set<string>([root]);
  for (const name of files.byName.keys()) {
    for (const dir of ancestors(dirnamePath(name), root)) {
      if (dirs.has(dir)) {
        break;
      }
      dirs.add(dir);
    }
  }
  const named = new Map<string, readonly string[]>([
    [root, workflows.readings.flatMap(pathsNamed).map((one) => one.path)],
  ]);
  for (const dir of dirs) {
    const read = readDocument(host, joinPath(dir, MANIFEST));
    if (read !== undefined && isRecord(read.value)) {
      const own = manifestReadings(host, dir, read.value)
        .flatMap(pathsNamed)
        .map((one) => one.path);
      named.set(dir, [...own, ...(named.get(dir) ?? [])]);
    }
  }
  const found: { path: string; manifestDir: string }[] = [];
  for (const [manifestDir, paths] of named) {
    for (const path of new Set(paths)) {
      const below = SCRIPT_FILE.test(path) ? relativePath(root, path) : undefined;
      if (
        below !== undefined &&
        !inInstalledPackages(below) &&
        !files.byName.has(path) &&
        host.kindOf(path) === "file"
      ) {
        found.push({ path, manifestDir });
      }
    }
  }
  return found;
}

/** What the command strings of one manifest, its scripts and nodemon's command, run. */
function manifestReadings(
  host: Host,
  dir: string,
  manifest: Record<string, unknown>,
): readonly CommandReading[] {
  return manifestCommands(host, dir, manifest).map(({ command }) => readCommands(command, dir));
}

/** What one manifest's command strings use, held with the whole text of nodemon's configuration. */
function manifestUses(host: Host, dir: string, manifest: Record<string, unknown>): CommandUses {
  const uses = usesOf(manifestReadings(host, dir, manifest));
  const texts = nodemonTexts(host, dir, manifest).map(({ text }) => text);
  return { ...uses, held: [uses.held, ...texts].join("\n") };
}

/** What the target root's workflow steps, git hooks and recipes use, held with their files' whole text. */
function workflowUses(workflows: Workflows): CommandUses {
  const uses = usesOf(workflows.readings);
  return { ...uses, held: [uses.held, ...workflows.texts].join("\n") };
}

/** What some command strings say about the packages they use. */
interface CommandUses {
  /** Every static word of their commands, which uses a dependency whose command it is. */
  readonly words: ReadonlySet<string>;
  /** The package each module a read command preloads by name is in. */
  readonly preloads: ReadonlySet<string>;
  /** The whole text of every string, which the dependency rule reads: each package or command name in it is a use. */
  readonly held: string;
}

function usesOf(readings: readonly CommandReading[]): CommandUses {
  return {
    words: new Set(
      readings.flatMap((one) =>
        one.commands.flatMap((command) => command.words.flatMap((word) => word ?? [])),
      ),
    ),
    preloads: new Set(
      readings
        .flatMap((one) => one.runs.flatMap(preloadedPackages))
        .flatMap((specifier) => packageOfSpecifier(specifier) ?? []),
    ),
    held: readings.map((one) => one.held).join("\n"),
  };
}

/** The declarations of the inventory a use written at one node belongs to. */
function ownersOf(file: SourceFile, held: Inventory, node: Node): readonly string[] {
  const parent = node.parent as Node | undefined;
  // A re-export names its module once for every specifier it declares, so the use is
  // each specifier's: deleting one of two leaves the module used.
  if (parent !== undefined && isExportDeclaration(parent) && parent.exportClause !== undefined) {
    const clause = parent.exportClause;
    const declared = isNamespaceExport(clause) ? [clause] : clause.elements;
    const owners = declared
      .map((one) => held.declarations.get(nodeKey(file, one)))
      .filter((id): id is string => id !== undefined);
    if (owners.length > 0) {
      return owners;
    }
  }
  for (let at: Node | undefined = node; at !== undefined; at = at.parent as Node | undefined) {
    const id = held.declarations.get(nodeKey(file, at));
    if (id !== undefined) {
      return [id];
    }
  }
  return [PROJECT_OWNER];
}

/**
 * Whether one identifier stands for a value or type of the scope it is written in, rather
 * than naming a member, a property or a label.
 */
function isScopeName(node: Identifier): boolean {
  const parent = node.parent as Node | undefined;
  if (parent === undefined || isShorthandPropertyAssignment(parent)) {
    return true;
  }
  const named = parent as {
    readonly name?: Node;
    readonly right?: Node;
    readonly propertyName?: Node;
    readonly label?: Node;
  };
  return (
    named.name !== node &&
    (parent.kind !== SyntaxKind.QualifiedName || named.right !== node) &&
    named.propertyName !== node &&
    named.label !== node
  );
}

/** What the packages a project's configuration brings in hold, which a file's needs are read against. */
interface ProgramTypes {
  /** The packages the program holds a file of. */
  readonly programPackages: ReadonlySet<string>;
  /** What the type packages a compiler would include automatically declare. */
  readonly automatic: AutomaticTypes;
}

/**
 * Records the needs of one file. A module specifier or a name of the file's scope that resolves to nothing, and that an
 * automatically included type package declares, uses that package.
 */
function fileNeeds<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  file: SourceFile,
  { programPackages, automatic }: ProgramTypes,
  use: (owners: readonly string[], named: Iterable<string>) => void,
): void {
  const specifiers = [...file.imports, ...file.moduleAugmentations].filter(isLiteralText);
  const bindings: { readonly node: Texted; readonly specifier: Texted }[] = [];
  const bound = new Set<Node>();
  const binding = new Set<Node>();
  for (const specifier of specifiers) {
    const names = bindingsOf(importOf(specifier));
    if (names.length > 0) {
      binding.add(specifier);
    }
    for (const name of names) {
      bindings.push({ node: name, specifier });
      bound.add(name);
    }
  }
  const names = new Set(bindings.map(({ node }) => node.text));
  const candidates: Identifier[] = [];
  const globals: Identifier[] = [];
  const visit = (node: Node): void => {
    if (isIdentifier(node) && !bound.has(node)) {
      if (names.has(node.text)) {
        candidates.push(node);
      } else if (automatic.globals.has(node.text) && isScopeName(node)) {
        globals.push(node);
      }
    }
    node.forEachChild(visit);
  };
  if (names.size > 0 || automatic.globals.size > 0) {
    visit(file);
  }
  const loads = runtimeLoads(file);
  const callees = loads.flatMap((load) => load.callees);
  const amdCallees = new Set(loads.flatMap((load) => (load.amd ? load.callees : [])));

  const asked = [
    ...specifiers,
    ...bindings.map(({ node }) => node),
    ...candidates,
    ...globals,
    ...callees,
  ];
  const handles: Handle<Brand>[] = asked.map((node) => project.handle(node));
  const resolved = project.symbolsAt(handles);

  const packagesOf = new Map<Node, readonly string[]>();
  specifiers.forEach((specifier, index) => {
    const named = new Set<string>();
    const byName = packageOfSpecifier(specifier.text);
    if (byName !== undefined) {
      named.add(byName);
    }
    const symbol = resolved[index];
    if (symbol === undefined) {
      automatic.modules.get(specifier.text)?.forEach((one) => named.add(one));
    }
    for (const declaration of symbol === undefined ? [] : canonicalDeclarations(symbol)) {
      const byPath = packageOfPath(declaration.path);
      if (byPath !== undefined) {
        named.add(byPath);
      }
    }
    packagesOf.set(specifier, [...named]);
  });

  const bySymbol = new Map<number, readonly string[]>();
  const byName = new Map<string, string[]>();
  bindings.forEach(({ node, specifier }, index) => {
    const packages = packagesOf.get(specifier) ?? [];
    byName.set(node.text, [...(byName.get(node.text) ?? []), ...packages]);
    const symbol = resolved[specifiers.length + index];
    if (symbol !== undefined) {
      bySymbol.set(symbol.id, packages);
    }
  });

  for (const specifier of specifiers) {
    // An import that binds names is used where a binding is; any other form, a bare
    // import, a re-export, an `import()` or an augmentation, is a use where it stands.
    const owners = binding.has(specifier) ? [] : ownersOf(file, held, specifier);
    use(owners, packagesOf.get(specifier) ?? []);
  }

  const offset = specifiers.length + bindings.length;
  candidates.forEach((node, index) => {
    let symbol = resolved[offset + index];
    const parent = node.parent as Node | undefined;
    if (parent !== undefined && isShorthandPropertyAssignment(parent) && parent.name === node) {
      symbol = project.shorthandValueAt(project.handle(parent));
    }
    // A name in a `with` body may be any binding it spells (program.33).
    const named =
      symbol !== undefined
        ? bySymbol.get(symbol.id)
        : inWithBody(node)
          ? byName.get(node.text)
          : undefined;
    if (named !== undefined) {
      use(ownersOf(file, held, node), named);
    }
  });
  const unresolvedAt = offset + candidates.length;
  globals.forEach((node, index) => {
    const symbol = resolved[unresolvedAt + index];
    if (symbol === undefined) {
      use(ownersOf(file, held, node), automatic.globals.get(node.text) ?? []);
    }
  });

  for (const reference of file.typeReferenceDirectives) {
    use(ownersOf(file, held, file), typePackages(reference.fileName, programPackages));
  }
  const calleesAt = unresolvedAt + globals.length;
  const decided = new Map<string, boolean>();
  const requires = new Set<Identifier>();
  callees.forEach((callee, index) => {
    const symbol = resolved[calleesAt + index];
    // The decision reads the callee's symbol, its written name and its platform name, and nothing else.
    const platform = amdCallees.has(callee) ? amdPlatform(callee) : "require";
    const key =
      symbol === undefined ? undefined : `${symbol.id}\u0000${platform}\u0000${callee.text}`;
    const answer =
      (key === undefined ? undefined : decided.get(key)) ??
      callsPlatform(project, platform, callee, symbol);
    if (key !== undefined) {
      decided.set(key, answer);
    }
    if (answer) {
      requires.add(callee);
    }
  });
  for (const { specifier, named, callees: through } of loads) {
    if (through.length === 0 || through.some((one) => requires.has(one))) {
      use(ownersOf(file, held, specifier), [named]);
    }
  }
}

/**
 * A call of one file that may load or resolve a package at run time: the literal specifier
 * naming it, and the names a `require` would be written with, of which one has to be a
 * `require` for the call to need the package; none for a use where it stands.
 */
interface RuntimeLoad {
  readonly specifier: Texted;
  readonly named: string;
  readonly callees: readonly Identifier[];
  /** Whether the specifier is an id of an AMD call's dependency list, its callee AMD's `define` or `require`. */
  readonly amd: boolean;
}

/**
 * The calls one file may load or resolve a package with at run time, each of whose first
 * argument is literal text naming a package: a `require()` call, which the compiler lists among
 * a file's imports only in a JavaScript file and only through the bare name; a `.resolve` of
 * another name, which needs it where that name is a `require`; and `import.meta.resolve` or
 * a `.resolve` of the name `require`, whatever it names, a use where it stands; and each id of
 * an AMD dependency list (references-ts.37), which needs it where the call is AMD's.
 */
function runtimeLoads(file: SourceFile): readonly RuntimeLoad[] {
  const found: RuntimeLoad[] = [];
  const visit = (node: Node): void => {
    const amd = amdLoadOf(node);
    if (amd !== undefined) {
      for (const { id } of amd.ids) {
        const named = packageOfSpecifier(id.text);
        if (named !== undefined) {
          found.push({ specifier: id, named, callees: [amd.callee], amd: true });
        }
      }
    } else if (isLiteralText(node) && inWithBody(node)) {
      // Whatever takes a text there may be a `require` (program.33).
      const named = packageOfSpecifier(node.text);
      if (named !== undefined) {
        found.push({ specifier: node, named, callees: [], amd: false });
      }
    } else if (isCallExpression(node)) {
      const [argument] = node.arguments;
      if (argument !== undefined && isLiteralText(argument)) {
        const named = packageOfSpecifier(argument.text);
        const callee = parenthesesRemoved(node.expression);
        const receiver =
          isPropertyAccessExpression(callee) && callee.name.text === "resolve"
            ? parenthesesRemoved(callee.expression)
            : undefined;
        const stands =
          receiver !== undefined &&
          ((isMetaProperty(receiver) && receiver.name.text === "meta") ||
            (isIdentifier(receiver) && receiver.text === "require"));
        const callees = stands
          ? []
          : [
              writtenName(callee),
              receiver === undefined ? undefined : writtenName(receiver),
            ].filter((one) => one !== undefined);
        if (named !== undefined && (stands || callees.length > 0)) {
          found.push({ specifier: argument, named, callees, amd: false });
        }
      }
    }
    node.forEachChild(visit);
  };
  visit(file);
  return found;
}

/**
 * The loads of one file whose specifier is a template that begins with literal text, a package
 * name's beginning, such as `eslint-${version}`: any package so named may be the one it loads.
 */
function computedLoads(
  file: SourceFile,
): readonly { readonly node: Node; readonly head: string }[] {
  const found: { node: Node; head: string }[] = [];
  const visit = (node: Node): void => {
    if (isCallExpression(node)) {
      const [argument] = node.arguments;
      const callee = parenthesesRemoved(node.expression);
      const loads =
        callee.kind === SyntaxKind.ImportKeyword ||
        (isIdentifier(callee) && callee.text === "require");
      if (loads && argument !== undefined && isTemplateExpression(argument)) {
        const head = argument.head.text;
        if (head !== "" && !/^[./#]/u.test(head) && !head.includes(":")) {
          found.push({ node: argument, head });
        }
      }
    }
    node.forEachChild(visit);
  };
  visit(file);
  return found;
}

/** The offset just past the JSON value that starts at `at` in text the parser has accepted. */
function valueEnd(text: string, at: number): number {
  const first = text.charAt(at);
  if (first === '"') {
    let end = at + 1;
    while (end < text.length && text.charAt(end) !== '"') {
      end += text.charAt(end) === "\\" ? 2 : 1;
    }
    return end + 1;
  }
  if (first === "{" || first === "[") {
    let depth = 0;
    let end = at;
    while (end < text.length) {
      const one = text.charAt(end);
      if (one === '"') {
        end = valueEnd(text, end);
        continue;
      }
      if (one === "{" || one === "[") {
        depth += 1;
      } else if (one === "}" || one === "]") {
        depth -= 1;
        if (depth === 0) {
          return end + 1;
        }
      }
      end += 1;
    }
    return end;
  }
  let end = at;
  while (end < text.length && !",}] \t\n\r".includes(text.charAt(end))) {
    end += 1;
  }
  return end;
}

/** The offset of the first character at or after `at` that is not JSON whitespace. */
function skipWhitespace(text: string, at: number): number {
  let end = at;
  while (end < text.length && " \t\n\r".includes(text.charAt(end))) {
    end += 1;
  }
  return end;
}

/**
 * Each member of the object starting at `at`, by its decoded key, at the offset of the
 * key's opening quote and of its value. A key written twice is its last occurrence,
 * which is the one the parser kept.
 */
function membersAt(text: string, at: number): Map<string, { key: number; value: number }> {
  const found = new Map<string, { key: number; value: number }>();
  let cursor = skipWhitespace(text, at + 1);
  while (text.charAt(cursor) === '"') {
    const keyEnd = valueEnd(text, cursor);
    const key = JSON.parse(text.slice(cursor, keyEnd)) as string;
    const value = skipWhitespace(text, skipWhitespace(text, keyEnd) + 1);
    found.set(key, { key: cursor, value });
    cursor = skipWhitespace(text, valueEnd(text, value));
    if (text.charAt(cursor) === ",") {
      cursor = skipWhitespace(text, cursor + 1);
    }
  }
  return found;
}

/** The line and column of one offset, a CR, an LF and a CRLF each ending a line. */
function lineAndColumn(text: string, offset: number): { line: number; column: number } {
  let line = 1;
  let start = 0;
  for (let at = 0; at < offset; at += 1) {
    const one = text.charAt(at);
    if (one === "\n" || (one === "\r" && text.charAt(at + 1) !== "\n")) {
      line += 1;
      start = at + 1;
    }
  }
  return { line, column: offset - start + 1 };
}

/** The installed copy of one dependency, read where the package manager puts it for the target. */
function installedOf(host: Host, root: string, name: string): InstalledDependency | undefined {
  for (const dir of ancestors(root)) {
    const at = joinPath(dir, INSTALLED_PACKAGES, name);
    const read = readDocument(host, joinPath(at, MANIFEST));
    if (read !== undefined && isRecord(read.value)) {
      const { bin, exports, peerDependencies: peers, types, typings } = read.value;
      const holds = (path: string): boolean => host.kindOf(joinPath(at, path)) === "file";
      // A string `bin` names one command, the package's name without its scope.
      return {
        peers: isRecord(peers) ? Object.keys(peers) : [],
        typed:
          types !== undefined ||
          typings !== undefined ||
          (exports !== undefined && JSON.stringify(exports).includes('"types"')) ||
          holds("index.d.ts"),
        // https://docs.expo.dev/modules/autolinking/
        linked: holds("expo-module.config.json"),
        commands:
          typeof bin === "string"
            ? bin === ""
              ? []
              : [name.slice(name.indexOf("/") + 1)]
            : isRecord(bin)
              ? Object.keys(bin)
              : [],
      };
    }
  }
  return undefined;
}

/** Every dependency the manifest text at `path` declares, in the order the text writes them. */
function declaredIn(
  text: string,
  manifest: Record<string, unknown>,
  path: string,
  scope: Module,
): DeclaredDependency[] {
  const sections = membersAt(text, skipWhitespace(text, 0));
  const declared: { readonly dependency: DeclaredDependency; readonly at: number }[] = [];
  for (const [member, section] of SECTIONS) {
    const value = manifest[member];
    const held = sections.get(member);
    if (!isRecord(value) || held === undefined) {
      continue;
    }
    for (const [name, { key }] of membersAt(text, held.value)) {
      const { line, column } = lineAndColumn(text, key);
      // No package has an empty name, and no reference can spell one.
      if (name === "") {
        throw new UsageError(
          `${path}:${String(line)}:${String(column)}: ${member} declares a dependency under an empty name`,
        );
      }
      declared.push({
        dependency: {
          name,
          section,
          position: { path, line, column, endLine: line },
          manifest: scope,
        },
        at: key,
      });
    }
  }
  return declared.sort((a, b) => a.at - b.at).map(({ dependency }) => dependency);
}

/** The key one declared dependency is known by: its manifest's path and its name. */
export function declarationKey(dependency: DeclaredDependency): string {
  return `${dependency.position.path}\u0000${dependency.name}`;
}

/** Whether a path below the target root lies in the directory `dir` below it, `""` being the root. */
function isInside(path: string, dir: string): boolean {
  return dir === "" || path.startsWith(`${dir}/`);
}

/** The directory below the target root a declared dependency's manifest is in, `""` being the root. */
function manifestDir(dependency: DeclaredDependency): string {
  const dir = dirnamePath(dependency.position.path);
  return dir === "." ? "" : dir;
}

/**
 * The declarations of one name a use written at `below` needs: those of the nearest
 * manifest at or above it that declares the name, or every one for a use no file holds.
 */
function nearestDeclaring(
  declarations: readonly DeclaredDependency[],
  below: string | undefined,
): readonly DeclaredDependency[] {
  if (below === undefined) {
    return declarations;
  }
  const enclosing = declarations.filter((dependency) => isInside(below, manifestDir(dependency)));
  const nearest = Math.max(-1, ...enclosing.map((dependency) => manifestDir(dependency).length));
  return enclosing.filter((dependency) => manifestDir(dependency).length === nearest);
}

/**
 * Adds to `needed` each declared dependency that the installed manifest of a needed or
 * run declared dependency names as a peer, until no further one joins: the declaration of
 * that name in the needing dependency's manifest or in a manifest above it, where the
 * installed peer is resolved from. `peers` holds each declaration's installed peers by
 * {@link declarationKey}.
 */
function addNeededPeers(
  declared: readonly DeclaredDependency[],
  peers: ReadonlyMap<string, readonly string[]>,
  needed: Set<string>,
  ran: ReadonlySet<string>,
): void {
  const pending = declared.filter(
    (dependency) => needed.has(declarationKey(dependency)) || ran.has(declarationKey(dependency)),
  );
  for (let next = pending.pop(); next !== undefined; next = pending.pop()) {
    const below = manifestDir(next);
    const named = new Set(peers.get(declarationKey(next)));
    for (const dependency of declared) {
      const key = declarationKey(dependency);
      if (
        !needed.has(key) &&
        named.has(dependency.name) &&
        (below === manifestDir(dependency) || isInside(below, manifestDir(dependency)))
      ) {
        needed.add(key);
        pending.push(dependency);
      }
    }
  }
}

/**
 * The run's dependency evidence over the target's manifest and those of `members` and
 * `nested` packages below the root: each declared dependency's position, what the projects,
 * scripts and workflow steps need, and what holds each needed one. A member in
 * `unbuilt` holds source only in configurations the run could not build. An unreadable
 * manifest declares nothing, nor does a nested package's uninstalled dependency, because
 * no run requires a nested package to be installed.
 */
export function dependenciesOf(
  host: Host,
  targetRoot: string,
  workflows: Workflows,
  perProject: readonly ProjectNeeds[],
  members: readonly string[] = [],
  unbuiltMembers: readonly string[] = [],
  nested: readonly string[] = [],
): Dependencies {
  const root = resolvePath(host.workingDirectory(), targetRoot);
  const scopeOf = packageScope(host, targetRoot);
  const manifests = new Map<string, string>([[root, MANIFEST]]);
  const unbuilt = new Set<string>();
  for (const dir of [...members, ...unbuiltMembers, ...nested]) {
    const below = relativePath(root, dir);
    if (below !== undefined && !manifests.has(dir)) {
      manifests.set(dir, `${below}/${MANIFEST}`);
    }
  }
  for (const dir of unbuiltMembers) {
    const path = manifests.get(dir);
    if (path !== undefined && dir !== root) {
      unbuilt.add(path);
    }
  }
  const workflow = workflowUses(workflows);
  const declared: DeclaredDependency[] = [];
  const ran = new Set<string>();
  const mentioned = new Set<string>();
  const peers = new Map<string, readonly string[]>();
  const uninstalledHere = new Set(nested);
  const packages = [...manifests].flatMap(([dir, path]) => {
    const read = readDocument(host, joinPath(dir, MANIFEST));
    if (read === undefined || !isRecord(read.value)) {
      return [];
    }
    const dependencies = declaredIn(read.text, read.value, path, scopeOf(path));
    const told = toolTexts(host, dir, read.value).join("\n");
    return [{ dir, dependencies, own: manifestUses(host, dir, read.value), told }];
  });
  for (const { dir, dependencies, own, told } of packages) {
    const held = `${own.held}\n${workflow.held}`;
    // A package manager puts the commands of the packages above on the path of a script.
    const below = packages.filter((one) => relativePath(dir, one.dir) !== undefined);
    for (const dependency of dependencies) {
      const found = installedOf(host, dir, dependency.name);
      if (found === undefined && uninstalledHere.has(dir)) {
        continue;
      }
      declared.push(dependency);
      const typesOf = dependencies.find((one) => typePackageOf(one.name) === dependency.name);
      if (
        heldNames(told, [dependency.name, ...(found?.commands ?? [])]).size > 0 ||
        found?.linked === true ||
        // The declaration files of another package may import a package that has no types.
        (typesOf !== undefined && installedOf(host, dir, typesOf.name)?.typed === false)
      ) {
        mentioned.add(declarationKey(dependency));
      }
      if (
        own.preloads.has(dependency.name) ||
        workflow.preloads.has(dependency.name) ||
        heldNames(held, [dependency.name]).size > 0
      ) {
        ran.add(declarationKey(dependency));
      }
      if (found === undefined) {
        continue;
      }
      peers.set(declarationKey(dependency), found.peers);
      const runs = (command: string): boolean =>
        own.words.has(command) ||
        workflow.words.has(command) ||
        below.some(
          (one) =>
            one.own.words.has(command) &&
            !one.dependencies.some(({ name }) => name === dependency.name),
        );
      if (found.commands.some(runs) || heldNames(held, found.commands).size > 0) {
        ran.add(declarationKey(dependency));
      }
    }
  }

  // A declaration several projects compile is one user, and a use any project makes is
  // a use, so the uses are merged by declaration before anything is counted.
  const needed = new Set<string>();
  const live = new Set<string>();
  const holders = new Map<string, Set<string>>();
  const byName = new Map<string, DeclaredDependency[]>();
  for (const dependency of declared) {
    byName.set(dependency.name, [...(byName.get(dependency.name) ?? []), dependency]);
  }
  const uses = new Map<string, Set<string>>();
  for (const project of perProject) {
    for (const [id, used] of project.uses) {
      const merged = uses.get(id) ?? new Set<string>();
      used.forEach((one) => merged.add(one));
      uses.set(id, merged);
    }
    for (const [path, named] of project.at) {
      const below = path === ANYWHERE ? undefined : relativePath(root, path);
      for (const [one, owners] of named) {
        // An import none of whose bindings is used is no evidence about the code using it.
        const unheld = owners.size === 0;
        for (const dependency of nearestDeclaring(byName.get(one) ?? [], below)) {
          const key = declarationKey(dependency);
          needed.add(key);
          if (unheld) {
            live.add(key);
          } else {
            const held = holders.get(key) ?? new Set<string>();
            owners.forEach((owner) => held.add(owner));
            holders.set(key, held);
          }
        }
      }
    }
  }
  for (const below of filesBelow(host, root, (name) => STYLED.test(name))) {
    for (const one of namesIn(textOf(host, joinPath(root, below))).loaded) {
      for (const dependency of nearestDeclaring(byName.get(one) ?? [], below)) {
        needed.add(declarationKey(dependency));
        live.add(declarationKey(dependency));
      }
    }
  }
  addNeededPeers(declared, peers, needed, ran);
  addNeededPeers(declared, peers, live, ran);
  for (const { quoted } of perProject) {
    for (const [path, names] of quoted ?? []) {
      for (const one of names) {
        for (const dependency of byName.get(one) ?? []) {
          const key = declarationKey(dependency);
          if (
            !needed.has(key) &&
            isInside(relativePath(root, path) ?? "", manifestDir(dependency))
          ) {
            mentioned.add(key);
          }
        }
      }
    }
  }
  for (const tool of declared) {
    for (const dependency of declared) {
      if (loadsUnnamed(tool.name, dependency.name)) {
        mentioned.add(declarationKey(dependency));
      }
    }
  }
  addNeededPeers(declared, peers, mentioned, new Set());
  const heldBy = new Map<string, readonly string[]>();
  for (const [key, held] of holders) {
    if (!live.has(key) && !ran.has(key)) {
      heldBy.set(key, [...held].sort(bytewise));
    }
  }
  const users = new Map<string, number>();
  for (const used of uses.values()) {
    used.forEach((one) => users.set(one, (users.get(one) ?? 0) + 1));
  }
  const names = new Set(declared.map((dependency) => dependency.name));
  const lastUses = new Map<string, readonly string[]>();
  const owners = new Map<string, Set<string>>();
  for (const [owner, used] of uses) {
    const sole = [...used].filter((one) => users.get(one) === 1 && names.has(one));
    if (sole.length > 0 && owner !== PROJECT_OWNER) {
      lastUses.set(owner, sole.sort(bytewise));
    }
    for (const one of used) {
      if (names.has(one)) {
        owners.set(one, (owners.get(one) ?? new Set<string>()).add(owner));
      }
    }
  }
  const fileLastUses = new Map<string, string[]>();
  for (const [one, held] of [...owners].sort(([a], [b]) => bytewise(a, b))) {
    const paths = new Set([...held].map((owner) => owner.replace(/:\d+:\d+$/u, "")));
    const [path] = paths;
    if (paths.size === 1 && path !== undefined && path !== PROJECT_OWNER) {
      fileLastUses.set(path, [...(fileLastUses.get(path) ?? []), one]);
    }
  }
  return { declared, needed, ran, mentioned, unbuilt, heldBy, lastUses, fileLastUses };
}
