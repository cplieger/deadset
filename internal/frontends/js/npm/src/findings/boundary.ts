import type { Carriers } from "../exposure.ts";

/** What the run knows about the code outside the target that can reach its declarations. */
export interface Boundary {
  readonly consumers: {
    /** The identifier of every consumer the scope declares. */
    readonly declared: readonly string[];
    /** The identifier of every declared consumer the run loaded. */
    readonly loaded: readonly string[];
  };
  /**
   * Whether the target's manifest declares `exports`, so code outside the target can
   * import no file the manifest does not name.
   */
  readonly encapsulated: boolean;
  /** The members a function outside the analysis fills, which it may read unseen. */
  readonly filledOutside?: ReadonlySet<string>;
  /** The files and declarations only a bundler's retry of an import Node leaves unresolved names. */
  readonly possiblyLoaded?: ReadonlySet<string>;
  /** The files code names by a path, whose exports the loader it hands the path to may read. */
  readonly addressed?: ReadonlySet<string>;
  /**
   * The types of the target each declaration hands to code that holds its values, which a
   * reference from outside the package reaches through it.
   */
  readonly carriers?: Carriers;
}
