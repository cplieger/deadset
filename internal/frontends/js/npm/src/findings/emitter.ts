import type { RunGraph } from "../analysis.ts";
import type { ResolvedConfig } from "../config.ts";
import type { Dependencies } from "../dependencies.ts";
import type { FileFacts } from "../file-facts.ts";
import type { Implementations } from "./implementations.ts";
import type { IntraFunctionFacts } from "../intra-function-parts.ts";
import type { Stores } from "../stores.ts";
import type { Boundary } from "./boundary.ts";

/**
 * What the graph transfer reads: the configuration the run resolved, the run's merged
 * reference graph, and the facts about the run's declarations beside it.
 */
export interface EmitterInput {
  readonly config: ResolvedConfig;
  /** The run's merged reference graph and the records the transfer restates beside it. */
  readonly run: RunGraph;
  /** The declarations carrying the deprecation marker in any configuration of the run. */
  readonly deprecated: ReadonlySet<string>;
  /** The stores into the run's declarations and the reads of them. */
  readonly stores: Stores;
  /** What the target's manifest declares, and what its projects need of it. */
  readonly dependencies: Dependencies;
  /** How the run's interfaces are implemented by its classes. */
  readonly implementations: Implementations;
  /** The target's files beside the graph: the source tree, and what a program holds by inclusion. */
  readonly files: FileFacts;
  /** What can reach the target from outside it: consumers, declared edges, and `exports`. */
  readonly boundary: Boundary;
  /** The parts of the run's declarations, which the inside-functions kinds are about. */
  readonly intraFunction: IntraFunctionFacts;
}
