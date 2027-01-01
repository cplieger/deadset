import type { PartialConfig } from "../config.ts";
import type { Host } from "../host.ts";
import { resolvePath } from "../paths.ts";
import type { Scope } from "../scope.ts";
import { openSession, type Engine } from "../session.ts";
import { classify, targetOwned, type Analyzed, type Classified } from "./classify.ts";
import { readingsOf, type Reading } from "./joined.ts";
import { planRun, programBuilds, type RunPlan } from "./plan.ts";

/** The run as the load phase opens it, valid only inside the reader it is handed to. */
interface OpenedRun {
  readonly plan: RunPlan;
  readonly classified: Classified;
  /** The analyzed configurations as they are read, several alike as one program. */
  readonly readings: readonly Reading<Analyzed>[];
  /**
   * Every file a configuration read from a file holds, absolute, so a file another
   * configuration compiles is no outside file. A program the run forms resolves no emitted
   * output back to its source, so its files are read as outside files too.
   */
  readonly runFiles: ReadonlySet<string>;
}

/** What one loaded run answered, beside its plan and its classification. */
export interface LoadedRun<Result> extends Omit<OpenedRun, "readings" | "runFiles"> {
  readonly result: Result;
}

/**
 * Plans the run, parses the files of every configuration in one snapshot of one client,
 * classifies every project, and hands the analyzed and the consumer projects to `read` while
 * the client answers. Each is classified and read in a snapshot of its own, so a run holds
 * what the compiler works out for one configuration at a time.
 * A run that cannot be analyzed ends with one {@link FailureExit} before `read` is called.
 */
export function loadRun<Result>(
  engine: Engine,
  host: Host,
  scope: Scope,
  config: PartialConfig,
  read: (opened: OpenedRun) => Result,
): LoadedRun<Result> {
  const plan = planRun(engine, host, scope, config);
  return openSession(
    engine,
    plan.plans.map((one) => one.configFile),
    { programs: programBuilds(host, plan.plans) },
    (session) => {
      const formed = new Set(
        plan.plans.filter((one) => one.written !== undefined).map((one) => one.configFile),
      );
      const runFiles = new Set(
        session.views
          .filter((view) => !formed.has(view.configFile))
          .flatMap((view) =>
            view
              .ownSourceFiles()
              .map((file) => resolvePath(host.workingDirectory(), file.fileName)),
          ),
      );
      // A file asked for here is one object in every later snapshot of the session, so what
      // classification says of a node holds where the project is read.
      const consumers = new Set(
        plan.plans.filter((one) => one.consumer !== undefined).map((one) => one.configFile),
      );
      for (const view of session.views) {
        if (!consumers.has(view.configFile)) {
          targetOwned(plan, view).ownSourceFiles();
        }
      }
      const classified = classify(
        engine,
        host,
        plan,
        new Set(session.views.map((view) => view.configFile)),
        session.apart,
      );
      return {
        plan,
        classified,
        result: read({
          plan,
          classified,
          readings: readingsOf(
            engine,
            host,
            classified.analyzed,
            (configFile, build) => (use) =>
              session.apart(configFile, build)((view) => use(targetOwned(plan, view))),
          ),
          runFiles,
        }),
      };
    },
  );
}
