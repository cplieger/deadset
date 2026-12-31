/**
 * What the tools of a package are told, as text: the members of its manifest a tool reads, the
 * documents beside it whose names start with a dot, and the modules a configuration module is
 * built from.
 */

import {
  isIdentifier,
  isPropertyAssignment,
  type Node,
  type SourceFile,
} from "@typescript/native/ast";
import { specifierCandidates, type ConfigurationFiles } from "./entries/configuration-files.ts";
import { relativeSpecifiers } from "./entries/static-module.ts";
import { entriesOf, filesIn } from "./fs/tree.ts";
import type { Host } from "./host.ts";
import { dirnamePath, joinPath } from "./paths.ts";
import type { SourceFiles } from "./source-files.ts";

/**
 * The members of a manifest that describe the package or list what it installs: the name of a
 * dependency in one of them is no use. Every other member is a tool's configuration.
 */
const DESCRIPTIVE_MEMBERS: ReadonlySet<string> = new Set([
  "author",
  "bin",
  "browser",
  "bugs",
  "bundleDependencies",
  "bundledDependencies",
  "contributors",
  "dependencies",
  "description",
  "devDependencies",
  "devEngines",
  "engines",
  "exports",
  "files",
  "funding",
  "homepage",
  "imports",
  "keywords",
  "license",
  "main",
  "maintainers",
  "module",
  "name",
  "optionalDependencies",
  "overrides",
  "packageManager",
  "peerDependencies",
  "peerDependenciesMeta",
  "pnpm",
  "repository",
  "resolutions",
  "scripts",
  "types",
  "typings",
  "version",
  "workspaces",
]);

/** A configuration document a tool reads beside a manifest or in a directory of its own there. */
const DOT_DOCUMENT = /^\.[\w-]+(?:rc|\.(?:jsonc?|ya?ml))$/u;
const DOCUMENT = /\.(?:jsonc?|ya?ml)$/u;

/** A directory beside a manifest that a tool reads its configuration from, no editor's or repository's. */
const TOOL_DIRECTORY = /^\.(?!git|github$|idea$|vscode$)/u;

/** The largest configuration document read, in characters: a longer one is a tool's cache. */
const DOCUMENT_LIMIT = 100_000;

/**
 * The text of each tool's configuration beside one manifest: the manifest's own members that
 * are one, the member's name included, since a tool reads the member it is named by, and each
 * document whose name, or whose directory's, starts with a dot, with the tool its name spells,
 * `husky` for `.huskyrc.json` and `typescript` for a `tsconfig.json`, which an editor reads too.
 */
export function toolTexts(
  host: Host,
  dir: string,
  manifest: Record<string, unknown>,
): readonly string[] {
  const paths = [
    ...filesIn(host, dir, (name) => DOT_DOCUMENT.test(name)),
    ...entriesOf(host, dir)
      .filter((one) => one.directory && TOOL_DIRECTORY.test(one.name))
      .flatMap(({ name: below }) =>
        filesIn(host, joinPath(dir, below), (name) => DOCUMENT.test(name)).map(
          (name) => `${below}/${name}`,
        ),
      ),
  ];
  const documents = paths.flatMap((path) => {
    try {
      const text = host.readFile(joinPath(dir, path));
      const tool = /^\.([\w-]+?)(?:rc)?(?:\.\w+)?$/u.exec(path)?.[1] ?? "";
      return text.length > DOCUMENT_LIMIT ? [] : [`${tool}\n${text}`];
    } catch {
      return [];
    }
  });
  const compiled = entriesOf(host, dir).some(({ name }) => /^tsconfig(?:\..+)?\.json$/u.test(name));
  const members = Object.entries(manifest).filter(([member]) => !DESCRIPTIVE_MEMBERS.has(member));
  return [
    JSON.stringify(Object.fromEntries(members)),
    ...documents,
    ...(compiled ? ["typescript"] : []),
  ];
}

/**
 * Each configuration module of a project and each own file one imports by a relative specifier,
 * until no further file joins, read against the manifest directory its module is: a tool's
 * configuration is often built by a helper several packages share.
 */
export function configurationChain(
  files: SourceFiles,
  modules: ConfigurationFiles["modules"],
): readonly { readonly file: SourceFile; readonly manifestDir: string }[] {
  const found = new Map<string, { readonly file: SourceFile; readonly manifestDir: string }>();
  const pending: { file: SourceFile; manifestDir: string }[] = [...modules];
  for (let next = pending.shift(); next !== undefined; next = pending.shift()) {
    const { file, manifestDir } = next;
    const key = `${file.fileName}\u0000${manifestDir}`;
    if (found.has(key)) {
      continue;
    }
    found.set(key, next);
    for (const specifier of relativeSpecifiers(file)) {
      const imported = specifierCandidates(dirnamePath(file.fileName), specifier)
        .map((path) => files.byName.get(path))
        .find((one) => one !== undefined);
      if (imported !== undefined) {
        pending.push({ file: imported, manifestDir });
      }
    }
  }
  return [...found.values()];
}

/**
 * The names one configuration module gives its objects' members without quotes, as PostCSS
 * names its plugins: `{ plugins: { autoprefixer: {} } }`.
 */
export function moduleKeys(
  file: SourceFile,
): readonly { readonly node: Node; readonly text: string }[] {
  const found: { node: Node; text: string }[] = [];
  const visit = (node: Node): void => {
    if (isPropertyAssignment(node) && isIdentifier(node.name)) {
      found.push({ node: node.name, text: node.name.text });
    }
    node.forEachChild(visit);
  };
  file.forEachChild(visit);
  return found;
}

/**
 * Per tool, by its package, the packages it loads by a name no configuration need spell: the
 * default of a setting, or whatever sibling its name pattern finds.
 */
const COMPANIONS: ReadonlyMap<string, RegExp> = new Map([
  // https://docs.astro.build/en/guides/images/#default-image-service
  ["astro", /^sharp$/u],
  // Its server runs on the fetch of undici, which its own manifest does not declare.
  ["@builder.io/qwik-city", /^undici$/u],
  // https://github.com/import-js/eslint-plugin-import#resolvers: set by its short name.
  ["eslint", /^eslint-import-resolver-/u],
  // https://jestjs.io/docs/configuration#testenvironment-string: also set in a test's own comment.
  ["jest", /^jest-environment-/u],
  // https://karma-runner.github.io/latest/config/plugins.html: every sibling is loaded.
  ["karma", /^karma-/u],
  // https://github.com/evanwashere/mitata: hardware counters are read where it is installed.
  ["mitata", /^@mitata\/counters$/u],
  // https://nuxt.com/docs/api/commands/typecheck
  ["nuxt", /^(?:typescript|vue-tsc)$/u],
  // https://github.com/nuxt/icon#server-bundle: every icon set installed is found.
  ["@nuxt/icon", /^@iconify-json\//u],
  ["@nuxt/ui", /^@iconify-json\//u],
  // https://reactrouter.com/explanation/special-files#entryservertsx: the default entry's imports.
  ["@react-router/dev", /^(?:isbot|@react-router\/node)$/u],
  ["@remix-run/dev", /^(?:isbot|@remix-run\/node)$/u],
  // https://github.com/ai/size-limit#plugins-and-presets: every sibling is loaded.
  ["size-limit", /^@size-limit\//u],
  // The declaration files of other packages may name what Node.js declares.
  ["typescript", /^@types\/node$/u],
  // https://vitest.dev/config/coverage: v8 is the provider where none is set.
  ["vitest", /^@vitest\/coverage-v8$/u],
]);

/** Whether `tool` loads the package `name` without a configuration that need name it. */
export function loadsUnnamed(tool: string, name: string): boolean {
  return COMPANIONS.get(tool)?.test(name) === true;
}
