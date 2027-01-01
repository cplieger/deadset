/**
 * The exemption lifecycle: the classes of reason for which a declaration the reference
 * graph alone would report is live all the same. A class is policy over what one
 * project's checker answers, and its detector names the declarations it holds back. This
 * module runs the detectors over one project, then settles every project's records
 * against the run: the writes they wait for, the interface methods they wait to be
 * called, and the mode and test files that decide which of them hold. It names no class:
 * the composition hands it the table of the classes it has.
 */

import type { ResolvedConfig } from "../config.ts";
import type { Inventory, Visibility } from "../inventory.ts";
import { byPosition, type Position } from "../position.ts";
import type { Reference } from "../references.ts";
import type { ProjectView } from "../session.ts";
import type { Mode } from "../tests/file-class.ts";
import { bytewise } from "../text/compare.ts";
import {
  TS_EXEMPTION_CLASSES,
  typescriptVisibilityOf,
  type ExemptionClass,
  type TSExemptionClass,
  type TypeScriptVisibility,
} from "./classes.ts";
import type { GeneratedFact } from "./generated-file.ts";
import { projectSites, type ProjectSites } from "./sites.ts";
import type { Templates } from "./template-field.ts";

/** One declaration an exemption class holds back, and the evidence it was found by. */
export interface Exemption extends Evidence {
  readonly class: TSExemptionClass;
}

/** The interface methods one retained class member implements, and whether its body is empty. */
interface Implementing {
  /** The declarations of the interface's methods the member answers, by identifier. */
  readonly methods: readonly string[];
  readonly empty: boolean;
}

/** One declaration a detector holds back, and where and why. */
export interface Evidence {
  /** The identifier of the declaration held back. */
  readonly id: string;
  /** One clause naming the relation, then the thing it relates to: `passed to JSON.stringify`. */
  readonly detail: string;
  /** Where the evidence is written, the first place where {@link sites} lists more. */
  readonly site: Position;
  /**
   * Every place of evidence written at more than one, in position order. All the declarations
   * held back at the same places share one list.
   */
  readonly sites?: readonly Position[];
  /** The declaration or the file that writes the evidence. The record holds only while it is live. */
  readonly whileLive?: string;
  /**
   * The interface methods the retained member implements, and whether its body is empty.
   * The record holds only while one of them is called through its interface.
   */
  readonly implementing?: Implementing;
  /**
   * Present where the record holds nothing live, but says that a value of the declaration's
   * type goes where nobody can tell who converts it or calls it by name, which caps a
   * finding about it.
   */
  readonly erased?: true;
  /**
   * Whether the record is the open retention's (references-ts.41): it holds nothing live,
   * settles against nothing, and the findings stage withholds its member's own finding as
   * an `allow` severity would.
   */
  readonly open?: {
    /** Whether the member is a class's getter or setter, which the write-only kind never names. */
    readonly accessor: boolean;
  };
}

/** What a detector reads of one project, while the project's view is open. */
export interface DetectorInput<Brand> {
  readonly project: ProjectView<Brand>;
  readonly held: Inventory;
  /** The references of the project's declarations to each other. */
  readonly references: readonly Reference[];
  /** The project's own calls, classes and parameters, walked once for every detector. */
  readonly sites: ProjectSites;
  readonly targetRoot: string;
  /** The configured templates, read once for the run. */
  readonly templates: Templates;
  /** The `ts` section, whose declarations the configured classes read. */
  readonly ts: ResolvedConfig["ts"];
  /** The absolute path of each declared consumer, whose modules are part of the analysis. */
  readonly consumers: readonly string[];
  /** The names read of a value whose type has no member of the name, as of one typed `any`. */
  readonly spoken: ReadonlySet<string>;
  /** The declarations code outside the analysis is given: what an entry exports, what a library publishes. */
  readonly roots: ReadonlySet<string>;
  /** The project's generated files, by path below the target root, each with what decided it. */
  readonly generated?: ReadonlyMap<string, GeneratedFact>;
}

/**
 * One class's detection over one project. The framework records each piece of evidence
 * under the class the table names the detector by, so a detector names no class.
 */
export type Detector = <Brand>(input: DetectorInput<Brand>) => readonly Evidence[];

/** The detector of each class one composition implements. */
export type Detectors = ReadonlyMap<TSExemptionClass, Detector>;

/**
 * Whether a class whose row states `allowed` may retain a member of one visibility. A
 * declaration the inventory does not hold has no visibility to refuse it by.
 */
function retainable(allowed: TypeScriptVisibility, visibility: Visibility | undefined): boolean {
  if (visibility === "private") {
    return allowed.private;
  }
  if (visibility === "private-name") {
    return allowed.privateName;
  }
  return true;
}

/**
 * Every record one project's detectors found, one per piece of evidence, before the run
 * settles which of them hold. Classes run in the vocabulary's order and a switched-off
 * class runs not at all; evidence on a private member the class's row says it cannot
 * retain is dropped, whatever the detector found.
 */
export function detect<Brand>(
  input: Omit<DetectorInput<Brand>, "sites">,
  detectors: Detectors,
  disabled: ReadonlySet<ExemptionClass>,
): readonly Exemption[] {
  const visibility = new Map(input.held.symbols.map((symbol) => [symbol.id, symbol.visibility]));
  const sited = { ...input, sites: projectSites(input.project, input.held) };
  return TS_EXEMPTION_CLASSES.flatMap((exemptionClass) => {
    const run = detectors.get(exemptionClass);
    if (run === undefined || disabled.has(exemptionClass)) {
      return [];
    }
    const allowed = typescriptVisibilityOf(exemptionClass);
    return run(sited).flatMap((evidence) =>
      retainable(allowed, visibility.get(evidence.id))
        ? [{ ...evidence, class: exemptionClass }]
        : [],
    );
  });
}

/** How many of the uncalled methods one record implements are named as what keeps its declaration. */
const NAMED = 64;

/** One project's records, and what decides which of them hold. */
interface ProjectRecords {
  readonly records: readonly Exemption[];
  readonly held: Inventory;
  /** The paths of the project's test files, those of test-support files aside. */
  readonly testFiles: ReadonlySet<string>;
  /** The paths of the run's test-support files. */
  readonly support: ReadonlySet<string>;
}

/** What the run settles every project's records against. */
interface Settling {
  /** Every reference of the run, a loaded consumer's included. */
  readonly references: readonly Reference[];
  readonly mode: Mode;
}

/** One project's records as the run holds them, and the references settling made. */
interface Settled {
  readonly records: readonly Exemption[];
  /**
   * A reference from each uncalled interface method to each implementation it alone
   * keeps, which then falls with the method, and, under a production mode, a test
   * reference to each declaration whose evidence a test file writes.
   */
  readonly references: readonly Reference[];
  /** The records whose evidence a test file writes, which hold nothing under a production mode. */
  readonly tested: readonly Exemption[];
}

/**
 * Every project's records settled against the run, in two steps. A record whose member
 * implements only methods nothing calls, an interface's or a class's, is dropped, unless
 * every implementation of such a method of an interface is empty. Under a production mode a
 * record whose evidence a test file writes holds nothing, and is a test reference to its
 * declaration, as a reference the test file wrote would be: one from each test-support file
 * and one from the first other test file, since a runner runs all of those alike.
 */
export function settle(projects: readonly ProjectRecords[], run: Settling): readonly Settled[] {
  const kindOf = new Map(
    projects.flatMap((one) => one.held.symbols.map(({ id, kind }) => [id, kind] as const)),
  );
  const called = new Set(run.references.map((reference) => reference.to));
  const bodies = new Map<string, boolean>();
  for (const record of projects.flatMap((one) => one.records)) {
    for (const method of record.erased === true ? [] : (record.implementing?.methods ?? [])) {
      bodies.set(method, (bodies.get(method) ?? true) && record.implementing?.empty === true);
    }
  }
  const uncalled = (method: string): boolean => {
    const kind = kindOf.get(method);
    return (
      !called.has(method) &&
      (kind === "method" || (kind === "interface-method" && bodies.get(method) !== true))
    );
  };
  return projects.map((project) => {
    const files = new Map(
      project.held.symbols
        .filter((symbol) => symbol.kind === "file")
        .map((symbol) => [symbol.position.path, symbol.id]),
    );
    const kept: Exemption[] = [];
    const references: Reference[] = [];
    const places = new Map<readonly Position[], Places>();
    const placesOf = (record: Exemption): Places => {
      const sites = record.sites ?? [record.site];
      const known = places.get(sites);
      if (known !== undefined) {
        return known;
      }
      const found = placed(sites, project, run.mode);
      places.set(sites, found);
      return found;
    };
    const tested: Reference[] = [];
    const spoken: Exemption[] = [];
    for (const record of project.records) {
      const implemented = record.implementing?.methods ?? [];
      if (implemented.length > 0 && implemented.every(uncalled)) {
        // What else calls a class's own method, as a framework does, calls it on that class alone.
        const named =
          record.erased === true
            ? []
            : implemented.filter((method) => kindOf.get(method) !== "method").slice(0, NAMED);
        references.push(
          ...named.map((method): Reference => ({
            from: method,
            to: record.id,
            position: record.site,
            use: "read",
            resolution: "override",
            test: false,
          })),
        );
        continue;
      }
      if (record.erased === true) {
        kept.push(record);
        continue;
      }
      const { production, tests } = placesOf(record);
      const { sites: _sites, ...one } = record;
      for (const position of tests) {
        spoken.push({ ...one, site: position });
        const from = files.get(position.path);
        if (from !== undefined) {
          tested.push({
            from,
            to: record.id,
            position,
            use: "read",
            resolution: "syntax",
            test: true,
            evidence: true,
          });
        }
      }
      if (production !== undefined) {
        kept.push({ ...one, site: production });
      }
    }
    return {
      records: exemptionsOf(kept),
      references: [...references, ...tested],
      tested: exemptionsOf(spoken),
    };
  });
}

/** Where one list of places leaves its evidence: the first production place, and the test ones. */
interface Places {
  readonly production: Position | undefined;
  readonly tests: readonly Position[];
}

function placed(sites: readonly Position[], project: ProjectRecords, mode: Mode): Places {
  const tests = new Map<string, Position>();
  let production: Position | undefined;
  for (const site of sites) {
    const support = project.support.has(site.path);
    if (!mode.production || (!support && !project.testFiles.has(site.path))) {
      production ??= site;
    } else {
      const file = support ? site.path : "";
      tests.set(file, tests.get(file) ?? site);
    }
  }
  return { production, tests: [...tests.values()] };
}

/**
 * Records as a run holds them: ordered by site, then class, then declaration, and one
 * per declaration, class, detail and file it holds while live, the one at the first
 * site. A fact found at many sites, or by several projects, is one record.
 */
export function exemptionsOf(found: readonly Exemption[]): readonly Exemption[] {
  const ordered = [...found].sort(
    (a, b) => byPosition(a.site, b.site) || bytewise(a.class, b.class) || bytewise(a.id, b.id),
  );
  const seen = new Set<string>();
  return ordered.filter((record) => {
    const fact = [record.id, record.class, record.detail, record.whileLive ?? ""].join("\u0000");
    if (seen.has(fact)) {
      return false;
    }
    seen.add(fact);
    return true;
  });
}
