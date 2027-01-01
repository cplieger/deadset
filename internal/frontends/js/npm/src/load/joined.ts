/**
 * The configurations read as one program. The builds, tests and samples of one package each
 * have a configuration, often under the same options, and each compiles the package again.
 * One program over the files of them all compiles each file the same way, once.
 */

import type { CreateSnapshotProgramParams } from "@typescript/native/sync";
import { isStringLiteralLikeNode } from "@typescript/native/ast";
import type { Host } from "../host.ts";
import { isRecord } from "../json-document.ts";
import { dirnamePath } from "../paths.ts";
import { isComponentFile } from "../position.ts";
import type { CompiledFor, Engine, ProgramBuild, ProjectView, Within } from "../session.ts";
import { bytewise } from "../text/compare.ts";
import type { CompilerOptions, ProgramPlan } from "./plan.ts";
import { installedPackage } from "./module-lookup.ts";
import { absolutePaths, optionsKey, OUTPUT_OPTIONS } from "./repeated.ts";

/** What one project holds that decides which others it is read with. */
export interface Extent {
  /** The files the configuration names. */
  readonly roots: readonly string[];
  /** The target's own files the program holds. */
  readonly own: ReadonlySet<string>;
  /** Every file the program holds. */
  readonly files: readonly string[];
  /** The own files that declare something every file of the program sees, in name order. */
  readonly open: readonly string[];
  /** Whether an own file is a component file, which only a project opened from a configuration reads. */
  readonly components: boolean;
  /** Every specifier an own file imports by. */
  readonly imports: ReadonlySet<string>;
  /** What the imports of each own file resolve to, in their order, as one text. */
  readonly links: ReadonlyMap<string, string>;
}

/** What one project holds, its own files the target's. */
export function extentOf<Brand>(project: ProjectView<Brand>): Extent {
  const own = project.ownSourceFiles();
  const imports = own.map((file) => file.imports.filter(isStringLiteralLikeNode));
  const resolved = project.resolvedFileNames(imports.flat()).values();
  return {
    roots: project.rootFiles,
    own: new Set(own.map((file) => file.fileName)),
    files: project.program.getSourceFileNames(),
    open: own
      .filter(
        (file) =>
          file.moduleAugmentations.length > 0 ||
          (!file.fileName.endsWith(".json") &&
            (file.externalModuleIndicator ?? file.commonJsModuleIndicator) === undefined),
      )
      .map((file) => file.fileName)
      .sort(bytewise),
    components: own.some(isComponentFile),
    imports: new Set(imports.flat().map(({ text }) => text)),
    links: new Map(
      own.map((file, at) => [
        file.fileName,
        (imports[at] ?? []).map(() => resolved.next().value ?? "").join("\u0000"),
      ]),
    ),
  };
}

/** One configuration of the run with what its project holds. */
interface Member {
  readonly plan: ProgramPlan;
  readonly extent: Extent;
  readonly within: Within;
}

/** The configurations one program is read for, and how it is read. */
export interface Reading<One> {
  readonly members: readonly [One, ...One[]];
  readonly within: Within;
  /** What the program stands for, where it is one over several configurations. */
  readonly joined?: readonly CompiledFor[];
}

/** What is known of the members of one program while it is put together. */
interface Group<One> {
  readonly key: string | undefined;
  readonly members: [One, ...One[]];
  readonly files: Set<string>;
  readonly imports: Set<string>;
  readonly options: CompilerOptions;
  readonly paths: Map<string, readonly string[]>;
}

/**
 * The readings of the configurations of a run, in the order of the first member of each. Those
 * discovery derived are read together where they have the same options, the same references, the
 * same type packages and the same files that declare something for every file, where `paths`
 * sends each specifier one of them imports to one place, and where the program over all of them
 * holds no more files than the largest configuration of the run, so joining them asks for no
 * more memory than the run needs anyway. A program that then reads anything otherwise than its
 * members do, as one that writes its output elsewhere may, is not used.
 */
export function readingsOf<One extends Member>(
  engine: Engine,
  host: Host,
  analyzed: readonly One[],
  opened: (configFile: string, build: ProgramBuild) => Within,
): readonly Reading<One>[] {
  const most = Math.max(0, ...analyzed.map((one) => one.extent.files.length));
  const groups: Group<One>[] = [];
  for (const one of analyzed) {
    const options = builtWith(one.plan);
    const group: Group<One> = {
      key: options === undefined ? undefined : keyOf(host, one.plan, options, one.extent),
      members: [one],
      files: new Set(one.extent.files),
      imports: new Set(one.extent.imports),
      options: options ?? one.plan.options,
      paths: new Map(Object.entries(absolutePaths(options ?? one.plan.options))),
    };
    const into = groups.find(
      (other) =>
        group.key !== undefined &&
        other.key === group.key &&
        other.files.union(group.files).size <= most &&
        agrees(other, group) &&
        agrees(group, other),
    );
    if (into === undefined) {
      groups.push(group);
      continue;
    }
    into.members.push(one);
    group.files.forEach((file) => into.files.add(file));
    group.imports.forEach((name) => into.imports.add(name));
    group.paths.forEach((targets, name) => into.paths.set(name, targets));
  }
  return groups.flatMap((group): Reading<One>[] => {
    const { members } = group;
    if (members.length > 1) {
      const within = opened(members[0].plan.configFile, programOver(engine, group));
      if (within((project) => compilesAlike(extentOf(project), group))) {
        const joined = members.map(({ plan, extent }) => ({
          configFile: plan.configFile,
          options: { ...(builtWith(plan) ?? plan.options) },
          files: [...extent.own],
        }));
        return [{ members, within, joined }];
      }
    }
    return members.map((one) => ({ members: [one], within: one.within }));
  });
}

/** Whether one program holds the files its members' own hold, and resolves their imports alike. */
function compilesAlike(
  { files, links }: Extent,
  group: Pick<Group<Member>, "files" | "members">,
): boolean {
  return (
    files.length === group.files.size &&
    files.every((file) => group.files.has(file)) &&
    group.members.every(({ extent }) =>
      [...extent.links].every(([file, to]) => links.get(file) === to),
    )
  );
}

/** Whether each specifier `one` maps goes to the same place in `other`, or is none of its imports. */
function agrees(
  one: Pick<Group<unknown>, "paths">,
  other: Pick<Group<unknown>, "paths" | "imports">,
): boolean {
  return [...one.paths].every(([name, targets]) => {
    const held = other.paths.get(name);
    if (held !== undefined) {
      return held.join("\u0000") === targets.join("\u0000");
    }
    const [before = "", after] = name.split("*");
    return ![...other.imports].some((specifier) =>
      after === undefined
        ? specifier === name
        : specifier.startsWith(before) && specifier.endsWith(after),
    );
  });
}

/** What the configurations read together share, or nothing where one is read alone. */
function keyOf(
  host: Host,
  plan: ProgramPlan,
  options: CompilerOptions,
  extent: Extent,
): string | undefined {
  if (plan.origin !== "derived" || plan.written !== undefined || extent.components) {
    return undefined;
  }
  const dir = dirnamePath(plan.configFile);
  return JSON.stringify([
    keyUnder({ ...options, paths: {} }, plan),
    extent.open,
    (options.types ?? []).map(
      (name) => installedPackage(host, dir, `@types/${name}`) ?? installedPackage(host, dir, name),
    ),
  ]);
}

/** The options one configuration is built with and its references, as one text; its name where they are its own. */
export function builtKey(plan: ProgramPlan): string {
  const options = builtWith(plan);
  return options === undefined ? plan.configFile : keyUnder(options, plan);
}

function keyUnder(options: CompilerOptions, plan: ProgramPlan): string {
  return optionsKey({ ...plan, options, build: { kind: "project" } });
}

/** What a written configuration may state beside the options of its plan for it to be joined. */
const STATED: ReadonlySet<string> = new Set([...OUTPUT_OPTIONS, "allowJs", "paths", "types"]);

/** The options one configuration is built with, or nothing where a written one states others. */
function builtWith({ build, options }: ProgramPlan): CompilerOptions | undefined {
  if (build.kind === "program") {
    return build.params.compilerOptions as CompilerOptions;
  }
  const stated = build.kind === "configuration" ? build.value["compilerOptions"] : undefined;
  if (!isRecord(stated)) {
    return options;
  }
  // A written configuration takes an option of the one it extends back by `null`.
  return Object.keys(stated).every((name) => STATED.has(name))
    ? Object.fromEntries(
        Object.entries<unknown>({ ...options, ...stated }).filter(([, value]) => value !== null),
      )
    : undefined;
}

/** One program over the files of every member, under the options they share. */
function programOver(
  engine: Engine,
  { members, options, paths }: Pick<Group<Member>, "members" | "options" | "paths">,
): ProgramBuild {
  const compilerOptions = {
    ...options,
    ...(paths.size === 0 ? {} : { paths: Object.fromEntries(paths) }),
  } as CreateSnapshotProgramParams["compilerOptions"];
  const entries = members.flatMap(({ plan }) =>
    plan.build.kind === "program" ? plan.build.entries : [],
  );
  const references = members[0].plan.parsed.projectReferences ?? [];
  return {
    kind: "program",
    params: {
      rootFiles: [...new Set(members.flatMap(({ extent }) => extent.roots))],
      compilerOptions,
      options: {
        ...(entries.length === 0
          ? {}
          : { moduleResolver: engine.createModuleResolver(compilerOptions, entries) }),
        ...(references.length === 0 ? {} : { projectReferences: references }),
      },
    },
  };
}
