import type { TimingInfo } from "@typescript/native/sync";
import { openSession, type Engine, type ProjectView } from "../src/session.ts";

/**
 * What a run does with one project. It carries its own type parameter so each
 * invocation gets a distinct `Brand`: a handle taken from one invocation's view is
 * not a handle another invocation's view accepts.
 */
type ProjectVisitor<Result> = <Brand>(project: ProjectView<Brand>) => Result;

/** One run's result: what the visitor answered for each project, and what it cost. */
interface SessionResult<Result> {
  /** One answer per configuration, in the order named. */
  readonly projects: readonly Result[];
  readonly timing: TimingInfo;
}

/**
 * Runs `visit` over the project {@link openSession} opens for each configuration, and answers
 * in their order; a configuration the snapshot opens nothing for throws before any visit.
 */
export function runSession<Result>(
  engine: Engine,
  configFiles: readonly string[],
  visit: ProjectVisitor<Result>,
): SessionResult<Result> {
  return openSession(engine, configFiles, {}, (opened) => {
    const unopened = configFiles.find(
      (configFile) => !opened.views.some((view) => view.configFile === configFile),
    );
    if (unopened !== undefined) {
      throw new Error(`${unopened} opened no project`);
    }
    return { projects: opened.views.map((view) => visit(view)), timing: engine.getTimingInfo() };
  });
}
