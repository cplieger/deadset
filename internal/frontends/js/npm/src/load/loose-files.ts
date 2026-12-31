/**
 * The programs a run forms for the TypeScript files no compiler configuration lists and no
 * test file rule joins to one, such as tests a loader runs as they are written. No build
 * names such a file, so the run judges none, and what it uses is used: each is read with the
 * options of the nearest configuration at or above it, beside that configuration's program,
 * where a global it declares changes no other file.
 */

import { sourcePaths } from "../file-facts.ts";
import type { Host } from "../host.ts";
import { ancestors, dirnamePath, joinPath, relativePath } from "../paths.ts";
import type { Engine } from "../session.ts";
import type { Configuration } from "./discover.ts";
import { FORMED_OPTIONS, RUNTIME_OPTIONS } from "./synthesize.ts";
import { byPreference } from "./test-joins.ts";
import { writtenPath } from "./workspace-programs.ts";

/** The name a program of loose files is written beside, made free by {@link writtenPath}. */
const LOOSE_CONFIGURATION = "tsconfig.loose.json";

interface Loose {
  /** The configurations of the run read from a file. */
  readonly configurations: readonly Configuration[];
  /** The files one of them lists or a test file rule joins to one, absolute. */
  readonly covered: ReadonlySet<string>;
  /** Whether a path is one git ignores, a build writes or a tool generates. */
  readonly output: (path: string) => boolean;
}

/** One configuration per directory whose configuration is the nearest to a loose file below `root`. */
export function looseConfigurations(
  engine: Engine,
  host: Host,
  root: string,
  { configurations, covered, output }: Loose,
): readonly Configuration[] {
  // A configuration that only references others states no option of theirs.
  const inDir = Map.groupBy(
    configurations
      .filter((one) => one.parsed.fileNames.length > 0)
      .map((one) => one.configFile)
      .sort(byPreference),
    dirnamePath,
  );
  const groups = new Map<string, { nearest: string | undefined; files: string[] }>();
  for (const path of sourcePaths(host, root)) {
    const file = joinPath(root, path);
    if (covered.has(file) || output(file)) {
      continue;
    }
    const dir = ancestors(dirnamePath(file), root).find((one) => inDir.has(one));
    const group = groups.get(dir ?? root) ?? {
      nearest: dir === undefined ? undefined : inDir.get(dir)?.[0],
      files: [],
    };
    group.files.push(file);
    groups.set(dir ?? root, group);
  }
  return [...groups].map(([dir, { nearest, files }]) => {
    const configFile = writtenPath(host, joinPath(dir, LOOSE_CONFIGURATION));
    const written = {
      ...(nearest === undefined ? {} : { extends: nearest }),
      compilerOptions:
        nearest === undefined
          ? { ...FORMED_OPTIONS, ...RUNTIME_OPTIONS.bundler }
          : { noEmit: true, composite: false, incremental: false },
      files,
      include: [],
      references: [],
    };
    return {
      id: relativePath(root, configFile) ?? configFile,
      configFile,
      origin: "derived",
      loose: true,
      parsed: engine.parseConfigJson(written, configFile),
      written,
    };
  });
}
