/**
 * The configurations that only repeat another one: a `tsconfig.build.json` beside the
 * `tsconfig.json` it extends lists fewer files and writes them elsewhere, and all it compiles
 * is compiled the same way there.
 */

import { resolvePath } from "../paths.ts";
import type { CompilerOptions, ProgramPlan } from "./plan.ts";

/** The options that decide what the compiler writes, or which errors it reports of unused code. */
export const OUTPUT_OPTIONS: ReadonlySet<string> = new Set([
  "composite",
  "configFilePath",
  "declaration",
  "declarationDir",
  "declarationMap",
  "emitBOM",
  "emitDeclarationOnly",
  "incremental",
  "inlineSourceMap",
  "inlineSources",
  "mapRoot",
  "newLine",
  "noEmit",
  "noEmitOnError",
  "noUnusedLocals",
  "noUnusedParameters",
  "outDir",
  "outFile",
  "pathsBasePath",
  "removeComments",
  "rootDir",
  "skipDefaultLibCheck",
  "skipLibCheck",
  "sourceMap",
  "sourceRoot",
  "stripInternal",
  "tsBuildInfoFile",
]);

/**
 * Per plan of a derived configuration that is built from files and options alone, each other one
 * that lists every file it lists, under the same options but for those of the output. Of two that
 * list the same files the first repeats none.
 */
export function repeatedBy(
  plans: readonly ProgramPlan[],
): ReadonlyMap<ProgramPlan, readonly ProgramPlan[]> {
  const comparable = plans
    .filter((plan) => plan.origin === "derived" && plan.build.kind !== "configuration")
    .map((plan, at) => ({
      plan,
      at,
      files: new Set(
        plan.build.kind === "program" ? plan.build.params.rootFiles : plan.parsed.fileNames,
      ),
      options: optionsKey(plan),
    }));
  const found = new Map<ProgramPlan, readonly ProgramPlan[]>();
  for (const one of comparable) {
    const holders = comparable.filter(
      (other) =>
        other !== one &&
        other.options === one.options &&
        (other.files.size > one.files.size ||
          (other.files.size === one.files.size && other.at < one.at)) &&
        [...one.files].every((file) => other.files.has(file)),
    );
    if (one.files.size > 0 && holders.length > 0) {
      found.set(
        one.plan,
        holders.map((other) => other.plan),
      );
    }
  }
  return found;
}

/** The `paths` of one configuration's options, each target by the place it names. */
export function absolutePaths(
  options: CompilerOptions,
): Readonly<Record<string, readonly string[]>> {
  const base: unknown = Reflect.get(options, "pathsBasePath");
  return Object.fromEntries(
    Object.entries(options.paths ?? {}).map(([name, targets]) => [
      name,
      targets.map((target) => resolvePath(typeof base === "string" ? base : "/", target)),
    ]),
  );
}

/** One plan's options and references that decide what the compiler reads and how, as one text. */
export function optionsKey(plan: ProgramPlan): string {
  const { build } = plan;
  const built = build.kind === "program" ? build.params.compilerOptions : plan.options;
  const mapped = Object.entries(absolutePaths(plan.options));
  const options = Object.entries({ ...built, paths: mapped } as Readonly<Record<string, unknown>>)
    .filter(([name, value]) => !OUTPUT_OPTIONS.has(name) && value !== undefined)
    .sort(([a], [b]) => (a < b ? -1 : 1));
  return JSON.stringify([build.kind, options, plan.parsed.projectReferences ?? []]);
}
