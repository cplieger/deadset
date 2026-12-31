/**
 * Which file an import of a workspace package's name is read from: the package
 * `node_modules` links the importer to or, with no link, the one its manifest depends on.
 * A source file the compiler reaches stands; any other file reads back to its source or to
 * a manifest target that is source, an ignored file to the source its path mirrors, a file
 * the package neither compiles nor writes is read as installed, and the rest is unresolved.
 */

import { emittedFrom } from "./emit-map.ts";
import { packageOfSpecifier } from "../dependencies.ts";
import { gitIgnored } from "../git-ignore.ts";
import type { Host } from "../host.ts";
import {
  ancestors,
  cannotStartPackageName,
  dirnamePath,
  joinPath,
  relativePath,
  resolvePath,
} from "../paths.ts";
import { filesByName, sourcesNamed, type FilesByName } from "../source-names.ts";
import { satisfies } from "../version-range.ts";
import type { Workspace, WorkspaceMember } from "./workspace.ts";
import { isRecord } from "../json-document.ts";
import { MANIFEST } from "../fs/manifest.ts";
import {
  dependencySpecifiers,
  installedPackage,
  manifestsAbove,
  type ManifestAt,
} from "./module-lookup.ts";

/** What the compiler's own resolution answered for one import. */
export interface DefaultResolution {
  readonly resolvedFileName: string;
  /** Whether the compiler reads the file as a library's rather than the program's own. */
  readonly isExternalLibraryImport?: boolean | undefined;
}

/** The answer for one import. */
export type MemberResolution =
  /** No member import, or one the compiler's resolution already reads as it should. */
  | { readonly kind: "default" }
  /** A member's source file, read as a file of the program. */
  | { readonly kind: "source"; readonly file: string; readonly member: string }
  /** A member import no source file answers for, with why. */
  | {
      readonly kind: "unresolved";
      readonly member: string;
      readonly reason: string;
    };

/** The manifest members that name an entry point for the subpath `.` without `exports`. */
const LEGACY_MEMBERS = ["types", "typings", "module", "main"] as const;

const SOURCE = /(?<!\.d)\.(?:[mc]?ts|tsx)$/u;
const OUTPUT = /(?:\.d\.[mc]?ts|\.[mc]?js|\.jsx)$/u;

function inside(dir: string, path: string): boolean {
  return relativePath(dir, path) !== undefined;
}

/** The `exports` entry one subpath selects, with what a pattern's `*` matched. */
function exportsEntry(
  exportsField: unknown,
  subpath: string,
): { readonly value: unknown; readonly match?: string } | undefined {
  const keys = isRecord(exportsField) ? Object.keys(exportsField) : [];
  const dotted = keys.filter((key) => key.startsWith(".")).length;
  // An object mixing subpath keys with others is invalid to Node; the compiler still
  // answers `.` from its `"."` key and no other subpath:
  // https://github.com/microsoft/typescript-go/blob/89d5d5b2849a0db0957065889ca58536fa6d2e4a/internal/module/resolver.go#L673-L695
  if (isRecord(exportsField) && dotted > 0 && dotted < keys.length) {
    return subpath === "." && Object.hasOwn(exportsField, ".")
      ? { value: exportsField["."] }
      : undefined;
  }
  const map = isRecord(exportsField) && dotted > 0 ? exportsField : { ".": exportsField };
  if (Object.hasOwn(map, subpath)) {
    return { value: map[subpath] };
  }
  let best: { readonly key: string; readonly prefix: number; readonly match: string } | undefined;
  for (const key of Object.keys(map)) {
    const star = key.indexOf("*");
    if (star < 0 || key.slice(star + 1).includes("*")) {
      continue;
    }
    const prefix = key.slice(0, star);
    const suffix = key.slice(star + 1);
    if (
      subpath.length >= key.length &&
      subpath.startsWith(prefix) &&
      subpath.endsWith(suffix) &&
      (best === undefined ||
        prefix.length > best.prefix ||
        (prefix.length === best.prefix && key.length > best.key.length))
    ) {
      best = {
        key,
        prefix: prefix.length,
        match: subpath.slice(prefix.length, subpath.length - suffix.length),
      };
    }
  }
  return best === undefined ? undefined : { value: map[best.key], match: best.match };
}

/** The leaf a condition set selects from one `exports` value, in the order Node reads it. */
function selected(value: unknown, conditions: ReadonlySet<string>): string | undefined {
  if (typeof value === "string") {
    return value;
  }
  if (Array.isArray(value)) {
    for (const alternative of value) {
      const found = selected(alternative, conditions);
      if (found !== undefined) {
        return found;
      }
    }
    return undefined;
  }
  if (!isRecord(value)) {
    return undefined;
  }
  for (const [key, held] of Object.entries(value)) {
    if (conditions.has(key)) {
      return selected(held, conditions);
    }
  }
  return undefined;
}

/** Every leaf one `exports` value carries, in document order. */
function leaves(value: unknown): readonly string[] {
  if (typeof value === "string") {
    return [value];
  }
  if (Array.isArray(value)) {
    return value.flatMap(leaves);
  }
  return isRecord(value) ? Object.values(value).flatMap(leaves) : [];
}

/** Whether one dependency specifier names one member, written from one directory. */
function dependsOn(specifier: string, member: WorkspaceMember, fromDir: string): boolean {
  const atPath = (path: string): boolean => resolvePath(fromDir, path) === member.dir;
  const inRange = (range: string): boolean =>
    member.version !== undefined && satisfies(member.version, range);
  if (specifier.startsWith("workspace:")) {
    const rest = specifier.slice("workspace:".length);
    if (cannotStartPackageName(rest)) {
      return atPath(rest);
    }
    const alias = /^((?:@[^/@]+\/)?[^/@]+)@(.*)$/u.exec(rest);
    const range = alias === null ? rest : (alias[2] ?? "");
    if (alias !== null && alias[1] !== member.name) {
      return false;
    }
    return range === "*" || range === "^" || range === "~" || inRange(range);
  }
  for (const protocol of ["file:", "link:"]) {
    if (specifier.startsWith(protocol)) {
      return atPath(specifier.slice(protocol.length));
    }
  }
  return inRange(specifier);
}

/** The resolution of member imports over one workspace. */
export interface WorkspaceResolver {
  readonly workspace: Workspace;
  /** Whether one specifier names a member at all, which is all that is asked before the compiler is. */
  names(specifier: string): boolean;
  /**
   * The member's source file one of its paths is or is compiled from, or `undefined`
   * where none is: a path that is build output and has no source is not one.
   */
  sourceOf(member: WorkspaceMember, path: string): string | undefined;
  /**
   * The answer for one import from one directory, under the conditions its resolution
   * mode selects. `answered` is the compiler's own resolution of it.
   */
  resolve(
    specifier: string,
    fromDir: string,
    conditions: ReadonlySet<string>,
    answered: DefaultResolution | undefined,
  ): MemberResolution;
}

/** The member one import names, the ambiguity named, or none. */
type Linked =
  | { readonly kind: "member"; readonly member: WorkspaceMember }
  | { readonly kind: "none" }
  | { readonly kind: "ambiguous"; readonly dirs: readonly string[] };

/** The member imports of one workspace, read from the members' sources. */
export function workspaceResolver(host: Host, workspace: Workspace): WorkspaceResolver {
  const links = new Map<string, string | undefined>();
  /** The directory the package `name` installed for one directory is, links followed. */
  const linkedFrom = (name: string, dir: string): string | undefined => {
    const key = `${name}\u0000${dir}`;
    if (!links.has(key)) {
      const installed = installedPackage(host, dir, name);
      let found: string | undefined;
      try {
        found = installed === undefined ? undefined : host.realPath(installed);
      } catch {
        found = undefined;
      }
      links.set(key, found);
    }
    return links.get(key);
  };

  const root = workspace.members[0]?.dir;
  const ignored = root === undefined ? () => false : gitIgnored(host, root);
  const manifests = new Map<string, ManifestAt | undefined>();
  /** The nearest manifest at or above one directory, up to the workspace's root. */
  const nearestManifest = (dir: string): ManifestAt | undefined => {
    if (!manifests.has(dir)) {
      const [nearest] = manifestsAbove(host, dir, root ?? dir);
      manifests.set(dir, nearest);
    }
    return manifests.get(dir);
  };

  const linkOf = (candidates: readonly WorkspaceMember[], fromDir: string): Linked => {
    const name = candidates[0]?.name ?? "";
    const linked = linkedFrom(name, fromDir);
    if (linked !== undefined) {
      const member = candidates.find((one) => one.dir === linked);
      return member === undefined ? { kind: "none" } : { kind: "member", member };
    }
    const scope = workspace.memberOf(joinPath(fromDir, MANIFEST));
    if (scope?.name === name) {
      return { kind: "member", member: scope };
    }
    // A package below the root that no workspace lists depends on a member as a member does.
    const owner = scope ?? nearestManifest(fromDir);
    const manifest = owner?.manifest;
    const declared = (manifest === undefined ? [] : dependencySpecifiers(manifest, name)).filter(
      (specifier) => typeof specifier === "string",
    );
    const matched = candidates.filter((member) =>
      declared.some((specifier) => dependsOn(specifier, member, owner?.dir ?? fromDir)),
    );
    const [one, two] = matched;
    if (one === undefined) {
      return { kind: "none" };
    }
    return two === undefined
      ? { kind: "member", member: one }
      : { kind: "ambiguous", dirs: matched.map((member) => member.dir) };
  };

  /** The files a member's configurations compile, which is what makes a file there source. */
  const compiled = (member: WorkspaceMember, path: string): boolean =>
    member.configurations.some((configuration) => configuration.fileNames.has(path));

  /**
   * The member's source an ignored output path mirrors: the path below one of its
   * directories, the deepest first, read below the member's own directory as an output
   * directory's tree mirrors its root directory's, which a build leaves in an ignored
   * directory however its configuration writes it.
   */
  const mirrored = (member: WorkspaceMember, path: string): string | undefined => {
    for (const dir of ancestors(dirnamePath(path), member.dir).filter((at) => at !== member.dir)) {
      const found = emittedFrom(path, { outDir: dir, sourceDirs: [member.dir] }).find(
        (candidate) =>
          SOURCE.test(candidate) && !ignored(candidate) && host.kindOf(candidate) === "file",
      );
      if (found !== undefined) {
        return found;
      }
    }
    return undefined;
  };

  const compiledByName = new Map<WorkspaceMember, FilesByName>();
  /**
   * The member's source an output path is built from as far as names tell, of the files its
   * configurations compile: a bundler writes its output as no configuration says.
   */
  const named = (member: WorkspaceMember, path: string): string | undefined => {
    const files =
      compiledByName.get(member) ??
      filesByName(member.configurations.flatMap(({ fileNames }) => [...fileNames]));
    compiledByName.set(member, files);
    const owner = {
      dir: member.dir,
      name: member.name,
      holds: (file: string) => workspace.memberOf(file) === member,
    };
    return OUTPUT.test(path) ? sourcesNamed(owner, path, files)[0] : undefined;
  };

  /**
   * The member's source one of its paths is, or is compiled from: a TypeScript source
   * file, the source an output path maps back to, or a file one of the member's
   * configurations compiles. `undefined` where none is.
   */
  const sourceOf = (member: WorkspaceMember, path: string): string | undefined => {
    if (SOURCE.test(path) && host.kindOf(path) === "file") {
      return path;
    }
    for (const { layout } of member.configurations) {
      const candidates = layout === undefined ? [] : emittedFrom(path, layout);
      const found = candidates.find((candidate) => host.kindOf(candidate) === "file");
      if (found !== undefined) {
        return found;
      }
    }
    const beside = emittedFrom(path, { sourceDirs: [] });
    const found = beside.find((candidate) => host.kindOf(candidate) === "file");
    if (found !== undefined) {
      return found;
    }
    if (ignored(path)) {
      return mirrored(member, path) ?? named(member, path);
    }
    if (host.kindOf(path) !== "file") {
      return named(member, path);
    }
    return compiled(member, path) ? path : undefined;
  };

  /** The targets a member's manifest names for one subpath, the selected one first. */
  const targetsOf = (
    member: WorkspaceMember,
    subpath: string,
    conditions: ReadonlySet<string>,
  ): readonly string[] => {
    const exportsField = member.manifest["exports"];
    if (exportsField !== undefined) {
      const entry = exportsEntry(exportsField, subpath);
      if (entry === undefined) {
        return [];
      }
      const first = selected(entry.value, conditions);
      const written = [...(first === undefined ? [] : [first]), ...leaves(entry.value)];
      const found = written
        .filter((target) => target.startsWith("./"))
        .map((target) =>
          entry.match === undefined ? target : target.replaceAll("*", entry.match),
        );
      return [...new Set(found)];
    }
    if (subpath === ".") {
      return LEGACY_MEMBERS.flatMap((field) => {
        const value = member.manifest[field];
        return typeof value === "string" ? [value] : [];
      });
    }
    return [
      subpath,
      `${subpath}.d.ts`,
      `${subpath}.js`,
      `${subpath}/index.d.ts`,
      `${subpath}/index.js`,
    ];
  };

  return {
    workspace,
    sourceOf,
    names: (specifier) => {
      const name = packageOfSpecifier(specifier);
      return name !== undefined && workspace.named.has(name);
    },
    resolve(specifier, fromDir, conditions, answered) {
      const name = packageOfSpecifier(specifier);
      const candidates = name === undefined ? undefined : workspace.named.get(name);
      if (name === undefined || candidates === undefined) {
        return { kind: "default" };
      }
      const subpath = specifier === name ? "." : `.${specifier.slice(name.length)}`;
      const linked = linkOf(candidates, fromDir);
      if (linked.kind === "none") {
        return { kind: "default" };
      }
      if (linked.kind === "ambiguous") {
        return {
          kind: "unresolved",
          member: name,
          reason: `${String(linked.dirs.length)} workspace packages are named ${name} (${linked.dirs.join(", ")}) and nothing links the importer to one of them; install the workspace, or declare the dependency with a range only one of them satisfies`,
        };
      }
      const { member } = linked;
      // A member no compiler configuration builds is read as the package manager
      // installed it, wherever the compiler's resolution found it, unless what it found is
      // a file the tree ignores, which no install wrote.
      if (
        answered !== undefined &&
        ((member.configurations.length === 0 && !ignored(answered.resolvedFileName)) ||
          !inside(member.dir, answered.resolvedFileName))
      ) {
        return { kind: "default" };
      }
      if (answered !== undefined) {
        const source = sourceOf(member, answered.resolvedFileName);
        if (source !== undefined) {
          return source === answered.resolvedFileName && answered.isExternalLibraryImport !== true
            ? { kind: "default" }
            : { kind: "source", file: source, member: member.name };
        }
      }
      const targets = targetsOf(member, subpath, conditions);
      for (const target of targets) {
        const source = sourceOf(member, joinPath(member.dir, target));
        if (source !== undefined) {
          return { kind: "source", file: source, member: member.name };
        }
      }
      // A file the member's configurations neither compile nor write, a hand-written
      // declaration file or a bundler's output, is read as the package manager installed it.
      if (answered !== undefined) {
        return { kind: "default" };
      }
      // A stylesheet or another asset is no module with a source, so the import of one
      // keeps the compiler's resolution.
      if (
        targets.some(
          (target) =>
            !SOURCE.test(target) &&
            !OUTPUT.test(target) &&
            host.kindOf(joinPath(member.dir, target)) === "file",
        )
      ) {
        return { kind: "default" };
      }
      const named = targets.length === 0 ? "no target" : targets.join(", ");
      const built = targets.some((target) => host.kindOf(joinPath(member.dir, target)) === "file");
      return {
        kind: "unresolved",
        member: name,
        reason: built
          ? `its manifest names ${named}, output no tsconfig*.json of the package maps back to source, and nothing installed links the importer to it; install the workspace, or point an exports condition the importing configuration's customConditions lists at its source`
          : member.configurations.length === 0
            ? `the package has no tsconfig*.json and its manifest names ${named}, which does not exist; build the package`
            : `its manifest names ${named}, which does not exist and which no tsconfig*.json of the package compiles to; build the package, give the tsconfig.json that compiles it an outDir and rootDir that map those targets, or point an exports condition the importing configuration's customConditions lists at its source`,
      };
    },
  };
}
