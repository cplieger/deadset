import { CODE, type Confidence } from "../contract/contract.generated.ts";
import type { InventorySymbol } from "../inventory.ts";
import { KINDS } from "../kinds.ts";
import { named } from "../graph/spell.ts";
import { parameterRef } from "../ref.ts";
import type { PartFact, PartKind } from "../intra-function-parts.ts";
import type { EmitterInput } from "./emitter.ts";
import { lineKey } from "./expected-errors.ts";

/**
 * The code each part kind is reported under, and what its finding says before the overlap
 * clause about the part `name` of the declaration `of`, as a message names it.
 */
const PART_KINDS: Readonly<
  Record<PartKind, { code: string; says: (name: string, of: string) => string }>
> = {
  parameter: {
    code: CODE.unusedParameter,
    says: (name, of) => `parameter ${name} of ${of} is never read in the body`,
  },
  result: {
    code: CODE.unusedResult,
    says: (name, of) => `result ${name} of ${of} is discarded at every call site`,
  },
  store: {
    code: CODE.deadStore,
    says: (name, of) => `value written to ${name} in ${of} is never read`,
  },
  statement: {
    code: CODE.unreachableStatement,
    says: (_name, of) => `statement of ${of} is unreachable`,
  },
  case: {
    code: CODE.unreachableCase,
    says: (name, of) => `case ${name} in ${of} is covered by an earlier case of the same switch`,
  },
};

/** A list of rules as a sentence names them. */
function spelled(rules: readonly string[]): string {
  if (rules.length < 2) {
    return rules.join("");
  }
  return `${rules.slice(0, -1).join(", ")} and ${rules.at(-1) ?? ""}`;
}

/** The compiler's rule of the parameter kind's overlap list, which reports only in a file it checks. */
const COMPILER_PARAMETER_RULE = "tsc --noUnusedParameters";

/**
 * The clause a message ends with: the other rules that report the part, or that none is
 * known. A parameter of a file the compiler does not check is no report of the compiler's.
 */
function overlapClause(overlap: readonly string[], part: PartFact): string {
  const rules =
    part.parameter?.checked === false
      ? overlap.filter((rule) => rule !== COMPILER_PARAMETER_RULE)
      : overlap;
  return rules.length === 1 && rules[0] === "none known"
    ? "no other rule is known to report it"
    : `also reported by ${spelled(rules)}`;
}

/** What a parameter's finding asks: its deletion, or, where a read parameter follows it, its rename. */
type ParameterVerdict =
  | { readonly fix: "delete"; readonly confidence: Confidence }
  | { readonly fix: "rename" }
  | undefined;

/**
 * Whether one unread parameter is reported, and how (DS1401's precondition). Of a free
 * signature it is deleted. Of a function used as a value, one a read parameter follows is
 * renamed to an underscore name, and any other is deleted, kept where the call's inference
 * may read its annotation. A deletion is `probable` where an unread annotation or a
 * contextual pattern may matter to the caller, or where `length` counts the parameter of
 * a function used as a value or of a root, whose holder may count it.
 */
function parameterVerdict(
  part: PartFact,
  free: ReadonlySet<string>,
  freeButValued: ReadonlySet<string>,
  rooted: ReadonlySet<string>,
): ParameterVerdict {
  const place = part.parameter;
  const counted = place?.counted === true;
  if (place?.inValue !== true && free.has(part.declaration)) {
    if (place?.annotated !== undefined) {
      return undefined;
    }
    return {
      fix: "delete",
      confidence: counted && rooted.has(part.declaration) ? "probable" : "certain",
    };
  }
  const valued = place?.inValue === true || freeButValued.has(part.declaration);
  if (!valued) {
    return undefined;
  }
  if (place?.beforeARead === true) {
    return { fix: "rename" };
  }
  if (place?.annotated === "steers") {
    return undefined;
  }
  const unseen = place?.annotated === "free" || place?.contextualPattern === true || counted;
  return { fix: "delete", confidence: unseen ? "probable" : "certain" };
}

/**
 * Whether one part is reported. A parameter needs its function's signature free to
 * change; a result needs that, every call in the loaded program to discard it, and every
 * call site to be in the loaded program, so a function with a root or one a module
 * exports to callers the run cannot see has no result to report. A store of test code on a
 * line where the types must fail is that check, and is not reported. Every other part is
 * reported wherever no project found it in use.
 */
function reported(
  input: EmitterInput,
  part: PartFact,
  test: boolean,
  rooted: ReadonlySet<string>,
  unknown: ReadonlySet<string>,
): boolean {
  const { free, freeButValued, discardedEverywhere } = input.intraFunction;
  switch (part.kind) {
    case "parameter":
      return parameterVerdict(part, free, freeButValued, rooted) !== undefined;
    case "result":
      return (
        free.has(part.declaration) &&
        discardedEverywhere.has(part.declaration) &&
        !unknown.has(part.declaration)
      );
    case "store":
      return !test || input.files.expectedErrors?.has(lineKey(part.position)) !== true;
    default:
      return true;
  }
}

/** One part the inside-functions family reports, with what its finding needs. */
interface ReportedPart {
  readonly part: PartFact;
  readonly code: string;
  readonly declaration: InventorySymbol;
  /** The part's own ref, which a parameter has, else its declaration's. */
  readonly ref: string;
  /** The finding's class where the part's own rule lowers it. */
  readonly confidence?: Confidence;
  /** A parameter the finding asks to rename rather than delete. */
  readonly rename: boolean;
}

/**
 * Every part the inside-functions family reports, `DS1401` to `DS1406`, whatever the
 * declaration's fate: the core withholds a part of test code no test reaches, and one of a
 * test of dead code.
 */
export function reportedParts(input: EmitterInput): readonly ReportedPart[] {
  const union = input.run.matrix.union;
  const byId = new Map(
    union.symbols.map((symbol, at) => [symbol.id, { symbol, test: union.test[at] === true }]),
  );
  const rooted = rootedIds(input);
  const unknown = callersUnknown(input);
  const out: ReportedPart[] = [];
  for (const part of input.intraFunction.parts) {
    const held = byId.get(part.declaration);
    if (held === undefined || !reported(input, part, held.test, rooted, unknown)) {
      continue;
    }
    const declaration = held.symbol;
    const verdict =
      part.kind === "parameter"
        ? parameterVerdict(
            part,
            input.intraFunction.free,
            input.intraFunction.freeButValued,
            rooted,
          )
        : undefined;
    out.push({
      part,
      code: PART_KINDS[part.kind].code,
      declaration,
      ref: part.kind === "parameter" ? parameterRef(declaration.ref, part.name) : declaration.ref,
      ...(verdict?.fix === "delete" && verdict.confidence !== "certain"
        ? { confidence: verdict.confidence }
        : {}),
      rename: verdict?.fix === "rename",
    });
  }
  return out;
}

/** The declarations a root names. */
function rootedIds(input: EmitterInput): ReadonlySet<string> {
  const union = input.run.matrix.union;
  return new Set(
    union.rooted.flatMap((root) => {
      const symbol = union.symbols[root.at];
      return symbol === undefined ? [] : [symbol.id];
    }),
  );
}

/**
 * The declarations whose callers the run may not see: each a root names, and each an
 * outside importer can name where the run's consumers are not all declared and loaded.
 */
function callersUnknown(input: EmitterInput): ReadonlySet<string> {
  const unknown = new Set(rootedIds(input));
  const { declared, loaded } = input.boundary.consumers;
  const closed = input.config.consumers.complete && declared.every((id) => loaded.includes(id));
  if (!closed) {
    for (const id of input.intraFunction.published) {
      unknown.add(id);
    }
  }
  return unknown;
}

/**
 * What a finding about one reported part says: the part and its declaration, the rename a
 * parameter a read parameter follows asks for, and the other rules that report the kind.
 */
export function partMessage({ part, code, declaration, rename }: ReportedPart): string {
  const said = PART_KINDS[part.kind].says(part.name, named(declaration));
  const message = rename
    ? `${said}, and a read parameter follows it, so rename it to _${part.name}`
    : said;
  return `${message}; ${overlapClause(KINDS.get(code)?.overlap?.ts ?? [], part)}`;
}
