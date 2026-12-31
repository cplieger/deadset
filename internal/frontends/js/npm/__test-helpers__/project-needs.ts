import { mkdirSync, rmSync, symlinkSync } from "node:fs";
import { dirname, join } from "node:path";
import { nodeHost } from "../src/node-host.ts";
import { targetConfigFiles, writeProject } from "./projects.ts";
import { configurationFiles } from "../src/entries/configuration-files.ts";
import { projectNeeds } from "../src/dependencies.ts";
import { sourceFilesOf } from "../src/source-files.ts";
import { readWorkflows } from "../src/entries/workflow-steps.ts";
import { discoverProjects } from "../src/load/discover.ts";
import { inventory } from "../src/inventory/enumerate.ts";
import { relativePath } from "../src/paths.ts";
import { scopeForDir } from "../src/scope.ts";
import { openEngine } from "../src/session.ts";
import { runSession } from "./session.ts";

/** The bound on one case, each of which loads a whole project. */
export const LOAD_TIMEOUT = 60_000;

/** What one project's needs say, every path below the project root. */
export interface Needs {
  /** Per declaration id, `""` for the configuration, the packages used inside it. */
  readonly uses: Record<string, string[]>;
  /** Per file, the packages a use written in it names. */
  readonly at: Record<string, string[]>;
}

/**
 * The needs of the one project `files` (paths below the root) make, with each path of `links`
 * linked to the directory it names.
 */
export function needsOf(
  files: Readonly<Record<string, string>>,
  links: Readonly<Record<string, string>> = {},
): Needs {
  const root = writeProject(files);
  try {
    for (const [path, target] of Object.entries(links)) {
      mkdirSync(dirname(join(root, path)), { recursive: true });
      symlinkSync(join(root, target), join(root, path));
    }
    const host = nodeHost();
    const engine = openEngine({ collectTiming: false });
    const configFiles = targetConfigFiles(discoverProjects(engine, host, scopeForDir(host, root)));
    const found: Needs[] = [];
    runSession(engine, configFiles, (project) => {
      const held = inventory(project, host, root);
      const parse = (fileName: string, text: string) => engine.parseSourceFile(fileName, text);
      const configuration = configurationFiles(host, root, sourceFilesOf(project, root), parse);
      const needs = projectNeeds(
        project,
        held,
        host,
        root,
        parse,
        configuration,
        readWorkflows(host, root),
      );
      const below = (path: string): string => relativePath(root, path) ?? path;
      const sorted = (named: ReadonlySet<string>): string[] => [...named].sort();
      found.push({
        uses: Object.fromEntries([...needs.uses].map(([id, named]) => [id, sorted(named)])),
        at: Object.fromEntries(
          [...needs.at].map(([path, named]) => [below(path), sorted(new Set(named.keys()))]),
        ),
      });
      return held;
    });
    const [only] = found;
    if (only === undefined || found.length !== 1) {
      throw new Error(`expected one project, read ${String(found.length)}`);
    }
    return only;
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}
