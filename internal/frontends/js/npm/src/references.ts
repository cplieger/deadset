/**
 * Every use one side's files make of the target's declarations: one walk and one batched
 * resolution per file, never a reference query per symbol, whose answers would depend on the
 * order the symbols are asked in. A reference carries its use, its position, the declaration
 * enclosing it and whether a test file made it; it carries no mode: which references a run
 * counts is the sweep's reading of this set.
 */

import { isPrefixUnaryExpression, SyntaxKind, type Node } from "@typescript/native/ast";
import type { Symbol as TSSymbol } from "@typescript/native/sync";
import { aliasChains, type ChainTarget } from "./alias-chain.ts";
import { augmentationReferences, mergedOutsideInterfaces } from "./augmentations.ts";
import { contextualUses } from "./contextual-uses.ts";
import { destructuring } from "./destructuring.ts";
import { specifierCandidates } from "./entries/configuration-files.ts";
import type { RunDirectories } from "./entries/run-directories.ts";
import { bindingsOf } from "./import-bindings.ts";
import { isLiteralText, sitesOf } from "./index/sites.ts";
import { heldName, nodeKey, type Inventory, type InventorySymbol } from "./inventory.ts";
import { dirnamePath, extensionOf, relativePath, relativeURLPath, resolvePath } from "./paths.ts";
import { isComponentFile } from "./position.ts";
import type { Position } from "./position.ts";
import { DEFAULT_BATCH_CAP, propertyTables } from "./query.ts";
import { READ_RULES } from "./references/read-rules.ts";
import { Sink } from "./references/sink.ts";
import { emitFile, prepared, type Pass } from "./references/sources.ts";
import type { ProjectView } from "./session.ts";
import { sourceFilesOf, type SourceFiles } from "./source-files.ts";
import { bytewise } from "./text/compare.ts";
import type { TestFile } from "./tests/file-class.ts";
import { markupNames } from "./exemptions/template-field.ts";
import { typeQueryAliases, typeQueryMembers } from "./type-query-alias.ts";
import { canonicalDeclarations } from "./canonical-order.ts";

/**
 * How one reference uses the declaration it names. An `evaluation` names a file: the
 * place it is written imports the module, which runs the module's top level and reads
 * none of what it exports. A `read` of a file reads the module's namespace. A
 * `decorator` names the declaration a decorator expression is attached to, which the
 * decorator receives when the class is defined.
 */
export type Use = "read" | "write" | "evaluation" | "decorator";

/**
 * Which path answered for one reference, provenance only: `batch`, a file's batched lookup;
 * `resolved-symbol`, the per-node lookup for its residue; `shorthand`, the value `{ a }` reads;
 * `alias`, a step along an import or export chain; `syntax`, the tree alone; `destructured`,
 * the property a pattern names; `contextual`, the member a literal property writes or a
 * value's position reads; `override`, the override a base call dispatches to; `keyed`, the
 * member a key selects; `by-name`, each declaration so spelled, where no one of them is named.
 */
export type Resolution =
  | "batch"
  | "resolved-symbol"
  | "shorthand"
  | "alias"
  | "syntax"
  | "destructured"
  | "contextual"
  | "override"
  | "keyed"
  | "by-name";

/** One use of one declaration by one declaration. */
export interface Reference {
  /**
   * The identifier of the declaration the referencing name is written inside. A
   * reference written outside every declaration of a file belongs to the file and
   * carries the file's own identifier, the way an import belongs to the file that
   * writes it rather than to the first declaration below it.
   */
  readonly from: string;
  /** The identifier of the declaration the reference names. */
  readonly to: string;
  /** Where the referencing name is written. */
  readonly position: Position;
  readonly use: Use;
  readonly resolution: Resolution;
  /** Whether a test file made the reference (`tests/file-class.ts`). */
  readonly test: boolean;
  /**
   * Present where only the name answered, the checker having failed (program.33): the
   * reference may be a use of any declaration so spelled, so the run holds what it names.
   */
  readonly guessed?: true;
  /**
   * Present on a reference of a `with` body, where the checker types nothing: the value may be
   * used in any way, so all that is declared inside what it reaches is held too (program.33).
   */
  readonly anyUse?: true;
  /**
   * Present on each read a use of a namespace value makes, the checker resolving the use to a
   * module or a `namespace` declaration, where the pass judges every use where it is read and
   * records the members each reads, and on a re-export's read of one: the read names no member
   * (references-ts.3 to .5).
   */
  readonly namespace?: true;
  /**
   * Present on a re-export's read of what it carries, and on an alias declaration's: it is no
   * use by itself, its uses being judged where it is read (references-ts.4), unless a root
   * names it, whose callers the analysis does not see.
   */
  readonly reexport?: true;
  /**
   * The identifier of the consumer whose file made the reference, absent for one the
   * target made. A consumer's declarations are no declarations of the run, so such a
   * reference comes from outside the inventory, and its position is rendered against
   * the consumer's root.
   */
  readonly consumer?: string;
  /** Made by a target file no project of the run holds, so it enters as a consumer's reference does. */
  readonly unheld?: true;
  /** Made by the exemption evidence a test file carries rather than by a name it writes. */
  readonly evidence?: true;
  /**
   * On a write, the local names of the writing file's import bindings that only the
   * values its file writes into the same declaration use, which deleting the
   * declaration with its writes deletes too.
   */
  readonly alone?: readonly string[];
  /**
   * The declarations whose deletion with their writes deletes the referencing name,
   * innermost first: `from` where the name is in its own annotation, then each declaration
   * a write of the same file stores into whose stored value holds the name. Absent where
   * there is none, and on a consumer's reference.
   */
  readonly carriers?: readonly string[];
}

/** The consumer one reference pass reads the files of, beside the target it names. */
export interface ConsumerSide {
  /** The name the consumer publishes itself under. */
  readonly id: string;
  /** The consumer's directory, absolute: the files below it are its own. */
  readonly root: string;
}

/** One side's references, in position order. */
export interface References {
  readonly references: readonly Reference[];
  /**
   * Each load by a computed path a production file of the target writes whose files the
   * analysis cannot name (confidence.26), in file then source order; none for a consumer.
   */
  readonly unseenLoads: readonly Position[];
  /**
   * The files, and the declarations an import binds there, that only a bundler's retry of a
   * specifier Node leaves unresolved names (program.38), each once, ascending.
   */
  readonly possiblyLoaded: readonly string[];
  /** The files a path of a file's own directory names (references-ts.46). */
  readonly addressed: readonly string[];
  /** The names read of a value whose type has no member of the name, as of one typed `any`. */
  readonly spoken: ReadonlySet<string>;
}

/** How one run resolves references. */
interface ReferenceOptions {
  /**
   * The greatest number of name nodes one batched lookup asks about. A batch is
   * answered by an array of its own length, so an uncapped batch over a large file
   * makes one answer proportional to that file. Absent takes {@link DEFAULT_BATCH_CAP}.
   */
  readonly batchCap?: number;
  /** Which of the side's files are test files. */
  readonly testFile: TestFile;
  /**
   * The consumer whose files the pass walks instead of the target's. Its files are the
   * program's own files below its root and not below the target root, each position is
   * rendered against its root, and only a reference to a declaration of `held`, the
   * target's, is recorded.
   */
  readonly consumer?: ConsumerSide;
  /** The directories a thread's path and a glob's root are read against. */
  readonly directories: RunDirectories;
  /** Whether the program is one the run formed to resolve as Node does (program.36). */
  readonly formedForNode?: boolean;
}

/** The declaration kinds of a property an object literal declares. */
const LITERAL_PROPERTY_KINDS: ReadonlySet<SyntaxKind> = new Set([
  SyntaxKind.PropertyAssignment,
  SyntaxKind.ShorthandPropertyAssignment,
  SyntaxKind.MethodDeclaration,
  SyntaxKind.GetAccessor,
  SyntaxKind.SetAccessor,
]);

/**
 * Every reference one side's files make to the target's declarations. `held` is the
 * target's inventory over the files the project holds, where a resolved symbol is looked up;
 * positions render against `targetRoot`, or a consumer's root as
 * {@link ReferenceOptions.consumer} states. The order is by position, then the declaration
 * named, the referencing declaration and the use: an alias chain or a bare star re-export
 * names several at one position, and one name references one declaration once.
 */
export function references<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  targetRoot: string,
  options: ReferenceOptions,
): References {
  const cap = options.batchCap ?? DEFAULT_BATCH_CAP;
  const declarations = held.declarations;
  const chains = aliasChains(project, held);
  const tables = propertyTables(project.queries);
  const consumer = options.consumer;
  const directories = options.directories;
  const files =
    consumer === undefined
      ? project.ownSourceFiles()
      : project
          .ownSourceFiles()
          .filter(
            (file) =>
              relativePath(consumer.root, file.fileName) !== undefined &&
              relativePath(targetRoot, file.fileName) === undefined,
          );
  const ownPaths = project.ownPaths();
  const fileIds = new Set(
    held.symbols.filter((symbol) => symbol.kind === "file").map((symbol) => symbol.id),
  );
  const declaredAt = (node: Node): string | undefined =>
    declarations.get(nodeKey(node.getSourceFile(), node));
  const sink = new Sink(consumer?.root ?? targetRoot, options.testFile, consumer, declaredAt);

  let moduleBodies: ReadonlyMap<string, readonly InventorySymbol[]> | undefined;
  /**
   * The declarations one module holds directly: a file's top level, or the body of a
   * `declare module` whose name is a string. Any other declaration holds none here.
   */
  const declaredIn = (moduleId: string): readonly InventorySymbol[] => {
    if (moduleBodies === undefined) {
      const byModule = new Map<string, InventorySymbol[]>();
      for (const symbol of held.symbols) {
        if (fileIds.has(symbol.parent) || held.modules.has(symbol.parent)) {
          byModule.set(symbol.parent, [...(byModule.get(symbol.parent) ?? []), symbol]);
        }
      }
      moduleBodies = byModule;
    }
    return moduleBodies.get(moduleId) ?? [];
  };
  const closures = new Map<number, readonly ChainTarget[]>();
  /**
   * The read set of one namespace value (references-ts.3, .5), the one the pass gives every
   * whole use of it under both relations: every entry of its export table along its alias chain, and the read set of each entry that is a namespace
   * value the inventory declares, through every level, each value once.
   */
  const exportsRead = (module: TSSymbol): readonly ChainTarget[] => {
    const known = closures.get(module.id);
    if (known !== undefined) {
      return known;
    }
    const found = new Map<string, ChainTarget>();
    const add = (targets: readonly ChainTarget[]): void => {
      for (const target of targets) {
        if (!found.has(target.id)) {
          found.set(target.id, target);
        }
      }
    };
    const seen = new Set([module.id]);
    const queue = [module];
    for (const namespace of queue) {
      for (const exported of project.queries.exportsOfModule(namespace)) {
        add(chains.chainOf(exported));
        const inner = chains.namespaceOf(exported);
        if (inner !== undefined && !seen.has(inner.id) && chains.declarationsOf(inner).length > 0) {
          seen.add(inner.id);
          queue.push(inner);
        }
      }
    }
    const read = [...found.values()];
    closures.set(module.id, read);
    return read;
  };

  /** The member one namespace value's export table holds under `name` (`Pass.memberOf`). */
  const memberOf = (
    namespace: TSSymbol,
    name: string,
  ): { readonly targets: readonly ChainTarget[]; readonly inner: TSSymbol | undefined } => {
    const exported = project.queries.exportsOfModule(namespace).find((one) => one.name === name);
    return exported === undefined
      ? { targets: [], inner: undefined }
      : { targets: chains.chainOf(exported), inner: chains.namespaceOf(exported) };
  };
  let heldFiles: ReadonlyMap<string, string> | undefined;
  /**
   * What one name or text of a `with` body may be a use of (program.33): each declaration
   * bearing it, or the name an import of its file binds it to, any file where a namespace import
   * binds it, and each file of the target a text leads to from the directory of its own file or
   * from the one the program starts in.
   */
  const named = (node: Node): readonly string[] => {
    const text = `${isPrefixUnaryExpression(node.parent) && node.parent.operator === SyntaxKind.MinusToken ? "-" : ""}${heldName(node)}`;
    const { fileName } = node.getSourceFile();
    const imported = bindingsOf(node.getSourceFile()).filter(
      (binding) => binding.name.text === text,
    );
    const files = (heldFiles ??= new Map(
      held.symbols.flatMap((symbol) =>
        symbol.kind === "file"
          ? [[resolvePath(targetRoot, symbol.position.path), symbol.id] as const]
          : [],
      ),
    ));
    const led = isLiteralText(node)
      ? [dirnamePath(fileName), directories.workingDirectoryOf(fileName)].map((dir) =>
          [...specifierCandidates(dir, node.text), relativeURLPath(dir, node.text) ?? ""].find(
            (path) => files.has(path),
          ),
        )
      : [];
    return [
      ...new Set([
        ...(held.byName.get(text) ?? []),
        ...imported.flatMap((binding) =>
          binding.imported === undefined ? [...fileIds] : (held.byName.get(binding.imported) ?? []),
        ),
        ...led.flatMap((path) => (path === undefined ? [] : (files.get(path) ?? []))),
      ]),
    ];
  };

  // A type-query alias's own type names its export without using it; a use of the
  // global is the use, so it names every link of the export's chain as well.
  const aliases = project.ownSourceFiles().flatMap(typeQueryAliases);
  const unread = new Set<Node>(aliases.map((alias) => alias.type));
  const aliased = new Map<string, readonly ChainTarget[]>();
  if (aliases.length > 0) {
    const exported = project.symbolsAt(aliases.map((alias) => project.handle(alias.exported)));
    aliases.forEach((alias, index) => {
      const id = declaredAt(alias.declaration);
      const symbol = exported[index];
      if (id === undefined || symbol === undefined) {
        return;
      }
      aliased.set(
        id,
        chains.chainOf(symbol).map((target) => ({ ...target, stepped: true })),
      );
    });
  }
  /** One use's targets, then every link an alias global among them stands for, each once. */
  const throughAliases = (targets: readonly ChainTarget[]): readonly ChainTarget[] => {
    if (aliased.size === 0) {
      return targets;
    }
    const all = [...targets];
    const seen = new Set(targets.map((target) => target.id));
    for (const target of targets) {
      for (const forwarded of aliased.get(target.id) ?? []) {
        if (!seen.has(forwarded.id)) {
          seen.add(forwarded.id);
          all.push(forwarded);
        }
      }
    }
    return all;
  };

  const rules = READ_RULES.map((rule) => rule.start());
  const sites = files.map((file) => {
    const fileId = declaredAt(file) ?? "";
    return {
      file,
      fileId,
      ...sitesOf(file, declarations, fileId, unread, (node, from) => {
        for (const rule of rules) {
          rule.visit(node, { file, from });
        }
      }),
    };
  });
  const destructured = destructuring(project, cap, tables);
  const loadable = sites
    .filter((one) => fileIds.has(one.fileId))
    .map(({ file, fileId }) => ({ file, fileId }));
  const contextual = contextualUses(
    project,
    held,
    chains,
    sites.flatMap((one) => one.literals),
    sites.flatMap((one) => one.flows),
    cap,
    tables,
  );

  const writtenBy = new Map<string, readonly string[]>();
  for (const write of contextual.writes) {
    const property = write.at.parent;
    writtenBy.set(nodeKey(property.getSourceFile(), property), write.ids);
  }
  const forwardedCache = new Map<number, readonly ChainTarget[]>();
  /**
   * The members a literal property one symbol declares writes: a use of the property
   * reaches them, because the literal's type carries the data the member describes.
   */
  const forwarded = (symbol: TSSymbol): readonly ChainTarget[] => {
    const known = forwardedCache.get(symbol.id);
    if (known !== undefined) {
      return known;
    }
    const found: ChainTarget[] = [];
    for (const handle of writtenBy.size === 0 ? [] : canonicalDeclarations(symbol)) {
      if (!LITERAL_PROPERTY_KINDS.has(handle.kind) || !ownPaths.has(handle.path)) {
        continue;
      }
      const node = project.declarationAt(handle)?.node;
      const ids =
        node === undefined ? undefined : writtenBy.get(nodeKey(node.getSourceFile(), node));
      for (const id of ids ?? []) {
        if (!found.some((target) => target.id === id)) {
          found.push({ id, stepped: true });
        }
      }
    }
    forwardedCache.set(symbol.id, found);
    return found;
  };

  const bindings = new Map<Node, boolean>();
  /** Whether one declaration's name binds a namespace value, asked once per name. */
  const binding = (name: Node): boolean => {
    let known = bindings.get(name);
    if (known === undefined) {
      const symbol = project.symbolsAt([project.handle(name)])[0];
      known = symbol !== undefined && chains.namespaceOf(symbol) !== undefined;
      bindings.set(name, known);
    }
    return known;
  };
  let ownFiles: SourceFiles | undefined;
  const shorthands = new Map<Node, TSSymbol | undefined>();
  const pass: Pass<Brand> = {
    project,
    held,
    chains,
    tables,
    cap,
    sink,
    consumer: consumer !== undefined,
    directories,
    fileIds,
    fileIdByName: new Map(loadable.map((one) => [one.file.fileName, one.fileId])),
    loadableById: new Map(loadable.map((one) => [one.fileId, one.file])),
    destructured,
    unseenLoads: [],
    formedForNode: options.formedForNode === true,
    possiblyLoaded: new Set(),
    addressed: new Set(),
    spoken: new Set(),
    targetRoot,
    declaredIn,
    exportsRead,
    memberOf,
    named,
    targetsOf: (symbol) => {
      const through = forwarded(symbol);
      return through.length === 0
        ? chains.chainOf(symbol)
        : [...chains.chainOf(symbol), ...through];
    },
    throughAliases,
    ownFiles: () => (ownFiles ??= sourceFilesOf(project, targetRoot)),
    binding,
    shorthandValue: (assignment) => {
      if (!shorthands.has(assignment)) {
        shorthands.set(assignment, project.shorthandValueAt(project.handle(assignment)));
      }
      return shorthands.get(assignment);
    },
  };

  for (const site of contextual.writes) {
    const file = site.at.getSourceFile();
    sink.add(file, site.at, site.from, site.ids, "write", "contextual", site.at.parent);
  }
  for (const site of contextual.reads) {
    sink.add(site.at.getSourceFile(), site.at, site.from, site.ids, "read", "contextual");
  }
  for (const one of sites) {
    emitFile(prepared(one, pass, loadable), pass);
  }
  // Markup uses a component or a function some tool registers by its name alone, which a
  // declaration file says by a type query of the export.
  const components = sites.filter((one) => isComponentFile(one.file));
  if (components.length > 0) {
    const registered = new Map<string, ChainTarget[]>();
    const members = project.ownSourceFiles().flatMap(typeQueryMembers);
    project.symbolsAt(members.map((one) => project.handle(one.node))).forEach((symbol, index) => {
      const name = members[index]?.name;
      if (symbol !== undefined && name !== undefined) {
        registered.set(name, [...(registered.get(name) ?? []), ...chains.chainOf(symbol)]);
      }
    });
    const globals = new Map(
      aliases.map(({ declaration }) => [
        (declaration as { readonly name?: { readonly text?: string } }).name?.text ?? "",
        aliased.get(declaredAt(declaration) ?? "") ?? [],
      ]),
    );
    for (const { file, fileId } of components) {
      const names = markupNames(file.originalText, extensionOf(file.fileName));
      for (const [used, among] of [
        [names.components, registered],
        [names.values, globals],
      ] as const) {
        const targets = [...used].flatMap((name) => among.get(name) ?? []);
        sink.add(file, file, fileId, targets, "read", "syntax");
      }
    }
  }
  const context = { project, held, chains };
  for (const rule of rules) {
    for (const read of rule.reads(context)) {
      sink.add(
        read.file,
        read.at,
        read.from,
        [read.namespace === true ? { id: read.to, namespace: true } : read.to],
        read.use,
        read.via,
        undefined,
        read.production,
      );
    }
  }

  const merges = mergedOutsideInterfaces(project, held, pass.ownFiles());
  sink.extend(augmentationReferences(held, sink.made, merges.scripts, merges.interfaces));
  return {
    references: sink.finish(new Map(sites.map((one) => [one.file, one.uses]))),
    unseenLoads: pass.unseenLoads,
    possiblyLoaded: [...pass.possiblyLoaded].sort(bytewise),
    addressed: [...pass.addressed].sort(bytewise),
    spoken: pass.spoken,
  };
}
