/**
 * The configuration's two dials over a run's completed findings: the severity it gives a
 * code and the minimum confidence. Each decides whether the run reports a finding rather
 * than whether one exists, and a dial that withholds a root finding withholds its
 * component with it.
 */

import {
  FAMILY_KEY_LENGTH,
  type Confidence,
  type Severity,
} from "../contract/contract.generated.ts";
import type { CompletedFinding } from "../finding.ts";
import type { Graph } from "../liveness/graph.ts";
import { KINDS } from "../kinds.ts";
import { positionKey } from "../position.ts";
import type { Dials } from "../suppression/ledger.ts";
import { isPartSubject } from "../suppression/records.ts";
import { componentConfidenceOf } from "./confidence.ts";
import type { EmitterInput } from "./emitter.ts";
import { RANK } from "./subjects.ts";

/** How many findings the minimum confidence withheld at each confidence. */
export type Withheld = Readonly<Record<Confidence, number>>;

/**
 * The severity the configuration gives one code: the key naming the code, else the key
 * naming its family, else the code's default.
 */
export function severityOf(input: EmitterInput, code: string, fallback: Severity): Severity {
  const { severity } = input.config;
  const key = [code, code.slice(0, FAMILY_KEY_LENGTH)].find((one) => Object.hasOwn(severity, one));
  return key === undefined ? fallback : (severity[key] ?? fallback);
}

/** Whether the dials withhold a finding by its own severity or confidence. */
function dialed(
  finding: Pick<CompletedFinding, "severity" | "confidence">,
  minConfidence: Confidence,
): boolean {
  return finding.severity === "allow" || RANK[finding.confidence] < RANK[minConfidence];
}

/** The subject kinds the open retention holds back: data members (references-ts.41). */
const OPENED_KINDS: ReadonlySet<string> = new Set(["class-member", "type-member"]);

/**
 * Whether a finding is about a data member the open retention holds back, matched by the
 * declaration's kind, reference and position, never by name alone: the dials read it as
 * a finding at `allow`, so the sweep, its components and its confidences stay the run's.
 */
function openedBy(input: EmitterInput): (finding: CompletedFinding) => boolean {
  const opened = input.swept.opened;
  if (opened.size === 0) {
    return () => false;
  }
  const keys = new Set(
    input.swept.matrix.union.symbols
      .filter((symbol) => opened.has(symbol.id))
      .map((symbol) => `${symbol.ref}\u0000${positionKey(symbol.position)}`),
  );
  return (finding) =>
    finding.symbol.holder === undefined &&
    OPENED_KINDS.has(finding.symbol.kind) &&
    keys.has(`${finding.symbol.ref}\u0000${positionKey(finding.position)}`);
}

/**
 * Each declaration file's extension, with the extension of the source module it types when
 * it is written beside one: the compiler resolves an import of `x.mjs` to `x.d.mts` where
 * both exist, while the runtime loads `x.mjs` (references-ts.45).
 */
const SIDECARS: readonly (readonly [declaration: string, source: string])[] = [
  [".d.mts", ".mjs"],
  [".d.cts", ".cjs"],
  [".d.ts", ".js"],
];

/** Each source module a declaration file written beside it types (references-ts.45). */
export function typedModules(union: Graph): ReadonlySet<string> {
  const files = new Set(
    union.symbols.filter((symbol) => symbol.kind === "file").map((symbol) => symbol.position.path),
  );
  const typed = new Set<string>();
  for (const path of files) {
    for (const [declaration, source] of SIDECARS) {
      const module = `${path.slice(0, path.length - declaration.length)}${source}`;
      if (path.endsWith(declaration) && files.has(module)) {
        typed.add(module);
      }
    }
  }
  return typed;
}

/**
 * Whether a finding is on a declaration of a source module the run judges beside a
 * declaration file it judges that types it, matched by the finding's file: the analysis
 * sees the uses of the module through the declaration file, so the dials read every such
 * finding as one at `allow` and the sweep, its components and its confidences stay the
 * run's (references-ts.45). A dead component holding a finding about a declaration a side
 * of a declared cross-language edge names, read at the declaration's own site as the edge
 * evaluation reads it, is read as the run finds it, every finding of it included: a side
 * the dials withheld would be evaluated `live`, and the merge would no longer drop the
 * component when the other language uses that side.
 */
function typedBy(
  input: EmitterInput,
  findings: readonly CompletedFinding[],
): (finding: CompletedFinding) => boolean {
  const typed = typedModules(input.swept.matrix.union);
  if (typed.size === 0) {
    return () => false;
  }
  const sides = new Set(input.boundary.edges.map((side) => side.symbol));
  const named = new Set(
    input.swept.matrix.union.symbols
      .filter((symbol) => symbol.kind !== "file" && sides.has(symbol.ref))
      .map((symbol) => symbol.id),
  );
  const edged = new Set(
    findings
      .filter(
        (finding) =>
          !isPartSubject(finding.symbol.kind) && named.has(positionKey(finding.position)),
      )
      .map((finding) => finding.component.id),
  );
  return (finding) => typed.has(finding.position.path) && !edged.has(finding.component.id);
}

/**
 * The configuration's dials over one run's completed findings. A finding at `allow` or
 * below the minimum confidence is withheld, and so is every finding of the component of a
 * root the dials withhold, because a symbol that falls with a root is dead only through it
 * and its deletion does not compile while the root stays. A withheld finding that is no
 * root withholds itself alone.
 */
function dialsOf(
  input: EmitterInput,
  findings: readonly CompletedFinding[],
): Dials<CompletedFinding> {
  const minConfidence = input.config.analysis.min_confidence;
  const opened = openedBy(input);
  const typed = typedBy(input, findings);
  const held = (finding: CompletedFinding): boolean => opened(finding) || typed(finding);
  const own = (finding: CompletedFinding): boolean =>
    held(finding) || dialed(finding, minConfidence);
  const components = new Set(
    findings
      .filter(
        (finding) =>
          finding.component.root &&
          (held(finding) ||
            dialed({ ...finding, confidence: componentConfidenceOf(finding) }, minConfidence)),
      )
      .map((finding) => finding.component.id),
  );
  return {
    allows: (code) => {
      const row = KINDS.get(code);
      return row !== undefined && severityOf(input, code, row.defaultSeverity) === "allow";
    },
    withholds: (finding) => own(finding) || components.has(finding.component.id),
  };
}

/**
 * The dials over the findings a record could name, each read against the sweep that
 * produced it, so a component one sweep numbers withholds nothing of the other's.
 */
export function dialsOver(
  marked: { readonly input: EmitterInput; readonly found: readonly CompletedFinding[] },
  unmarked: { readonly input: EmitterInput; readonly found: readonly CompletedFinding[] },
): Dials<CompletedFinding> {
  const own = dialsOf(marked.input, marked.found);
  const before = dialsOf(unmarked.input, unmarked.found);
  const fromUnmarked = new Set(unmarked.found);
  return {
    allows: own.allows,
    withholds: (finding) =>
      fromUnmarked.has(finding) ? before.withholds(finding) : own.withholds(finding),
  };
}

/** The findings of one run's completed findings that no dial withholds, in the order given. */
export function reportable(
  input: EmitterInput,
  findings: readonly CompletedFinding[],
): readonly CompletedFinding[] {
  const dials = dialsOf(input, findings);
  return findings.filter((finding) => !dials.withholds(finding));
}

/** The run's input with the minimum confidence at its lowest, which withholds nothing. */
function atPossible(input: EmitterInput): EmitterInput {
  const { config } = input;
  return {
    ...input,
    config: { ...config, analysis: { ...config.analysis, min_confidence: "possible" } },
  };
}

/**
 * The findings the dials withhold only because their confidence is below the minimum, each
 * counted at the confidence this run gives it: the dials at the lowest minimum keep them.
 */
export function withheldOf(input: EmitterInput, candidates: readonly CompletedFinding[]): Withheld {
  const dials = dialsOf(input, candidates);
  const lowest = dialsOf(atPossible(input), candidates);
  const counts = { certain: 0, probable: 0, possible: 0 };
  for (const finding of candidates) {
    if (dials.withholds(finding) && !lowest.withholds(finding)) {
      counts[finding.confidence] += 1;
    }
  }
  return counts;
}
