/**
 * How each candidate's finding reads (contract/grammar/graph.md "Findings"): the subject's
 * kind and name, its last line, the sentence about a subject nothing references and, where
 * it differs, about one only dead code or tests reference, and the details the front end
 * states. The host writes every other member of the published finding.
 */

import { CODE } from "../contract/contract.generated.ts";
import type { EmitterInput } from "../findings/emitter.ts";
import { subjectsOf, type Subjects, type WrittenSubject } from "../findings/subjects.ts";
import { displayName, WORDS, type InventorySymbol } from "../inventory.ts";
import { byPosition, type SpanPosition } from "../position.ts";
import type { DependencySection } from "../ref.ts";
import { bytewise } from "../text/compare.ts";
import type { RecordValue } from "./frame.ts";
import type { Graph } from "./union.ts";

/** One declaration a finding's details name, where it is written. */
interface PositionedSymbol {
  readonly ref: string;
  readonly name: string;
  readonly position: SpanPosition;
}

/** The members of a finding's `details` the front end states. */
interface SpelledDetails {
  /** On `DS1501` and `DS1503`: the visibility the subject's references support. */
  readonly narrowerVisibility?: "file" | "package";
  /** On `DS1201` and `DS1202`: the classes implementing the interface, in site order. */
  readonly implementations?: readonly PositionedSymbol[];
  /** On `DS1301` and `DS1404`: every position the subject is written at, in site order. */
  readonly writePositions?: readonly SpanPosition[];
  /** On `DS1701`: the manifest section that declares the dependency. */
  readonly dependencyClass?: DependencySection;
  /** The declared dependencies whose last use the subject's text writes. */
  readonly removesLastUseOf?: readonly string[];
}

/** Where one declaration is written, its last line no earlier than its first. */
export function positionOf(symbol: InventorySymbol): SpanPosition {
  return { ...symbol.position, endLine: Math.max(symbol.position.line, symbol.endLine) };
}

/** How a message names one declaration: the reader's word for its kind, and its name. */
export function named(symbol: InventorySymbol): string {
  return `${WORDS[symbol.kind]} ${symbol.name}`;
}

/** The visibility a member's message names, where it narrows the member's reach. */
function visibilityWord(symbol: InventorySymbol): string {
  switch (symbol.visibility) {
    case "private":
    case "private-name":
      return "private ";
    case "protected":
      return "protected ";
    case "public":
      return "";
  }
}

/** One finding's spelling before its strings are named in a fragment's table. */
export interface Spelled {
  readonly kind: string;
  readonly name: string;
  readonly endLine: number;
  readonly message: string;
  readonly referenced?: string;
  readonly details?: SpelledDetails;
}

/** The visibility each narrowing code names. */
const NARROWER: ReadonlyMap<string, "file" | "package"> = new Map([
  [CODE.redundantExportKeyword, "file"],
  [CODE.unnecessaryExport, "package"],
]);

/** The words for each section's dependency, as a message names one. */
const SECTION_WORDS: Readonly<Record<string, string>> = {
  dependency: "dependency",
  "dev-dependency": "development dependency",
  "peer-dependency": "peer dependency",
};

/** A spelling about a declaration of the union, its kind and name the declaration's. */
function about(
  symbol: InventorySymbol,
  message: string,
  referenced?: string,
  details?: Spelled["details"],
): Spelled {
  return {
    kind: symbol.kind,
    name: symbol.name,
    endLine: positionOf(symbol).endLine,
    message,
    ...(referenced === undefined || referenced === message ? {} : { referenced }),
    ...(details === undefined ? {} : { details }),
  };
}

/** The classes implementing one interface, positioned and in site order. */
function implementationsOf(input: EmitterInput, graph: Graph, id: string): PositionedSymbol[] {
  return [...(input.implementations.classes.get(id) ?? [])]
    .map((one) => graph.symbols[graph.at(one)])
    .filter((symbol): symbol is InventorySymbol => symbol !== undefined)
    .map((symbol) => ({ ref: symbol.ref, name: symbol.name, position: positionOf(symbol) }))
    .sort((a, b) => byPosition(a.position, b.position));
}

/**
 * How a finding of `code` about the declaration at `at` reads, from the facts alone. The
 * sentences the old findings emitters chose by the sweep's relation are both sent: the
 * reference-counting one as `message`, the reachability one as `referenced`.
 */
export function declarationSpelling(
  input: EmitterInput,
  graph: Graph,
  at: number,
  code: string,
): Spelled | undefined {
  const spelled = declarationWords(input, graph, at, code);
  const symbol = graph.symbols[at];
  if (spelled === undefined || symbol === undefined) {
    return spelled;
  }
  const last =
    symbol.kind === "file"
      ? input.dependencies.fileLastUses.get(symbol.position.path)
      : input.dependencies.lastUses.get(symbol.id);
  return last === undefined
    ? spelled
    : { ...spelled, details: { ...spelled.details, removesLastUseOf: last } };
}

/** A declaration's finding of code as its words read, before the dependencies it ends. */
function declarationWords(
  input: EmitterInput,
  graph: Graph,
  at: number,
  code: string,
): Spelled | undefined {
  const symbol = graph.symbols[at];
  if (symbol === undefined) {
    return undefined;
  }
  const subject = named(symbol);
  const dead = "is referenced only from declarations that are themselves dead";
  const qualified =
    code === CODE.unusedMember
      ? `${visibilityWord(symbol)}${subject}`
      : symbol.kind === "export-alias"
        ? subject
        : `${symbol.exported ? "exported" : "unexported"} ${subject}`;
  const made = graph.made[at];
  const production = made?.production ?? 0;
  const tests = made?.test ?? 0;
  switch (code) {
    case CODE.unusedExported:
      return about(
        symbol,
        `${qualified} has no reference in the target and none from any loaded consumer`,
        `${qualified} ${dead}`,
      );
    case CODE.unusedUnexported:
    case CODE.unusedMember:
      return about(symbol, `${qualified} has no reference in the target`, `${qualified} ${dead}`);
    case CODE.unreachableExport: {
      const outside = "and nothing outside can import the file that declares it";
      return about(
        symbol,
        `exported ${subject} has no reference in the target, ${outside}`,
        `exported ${subject} ${dead}, ${outside}`,
      );
    }
    case CODE.testOnlyUse: {
      const evidenceOnly = tests > 0 && tests === (graph.testEvidence[at] ?? 0);
      return about(
        symbol,
        evidenceOnly
          ? `${subject} is referenced from no file and kept only by evidence in test files`
          : `${subject} is referenced only from test files and never from production code`,
        evidenceOnly
          ? `${subject} ${dead} and kept only by evidence in test files`
          : `${subject} is referenced only from test files and from declarations that are themselves dead`,
      );
    }
    case CODE.testOfDeadCode:
      return about(symbol, `${subject} references only target symbols that are reported dead`);
    case CODE.deprecatedUnused:
      return about(symbol, `deprecated ${subject} has no production reference`);
    case CODE.unusedInterface:
      return about(
        symbol,
        tests > 0 && production === 0
          ? `${subject} is named as a type only from test files`
          : `nothing in the target names ${subject} as a type`,
        `${subject} is named as a type only from declarations that are themselves dead`,
        { implementations: implementationsOf(input, graph, symbol.id) },
      );
    case CODE.uncalledInterfaceMethod:
      return about(
        symbol,
        `no call site invokes or selects ${subject} through the interface`,
        undefined,
        { implementations: implementationsOf(input, graph, symbol.parent) },
      );
    case CODE.unusedEnumMember:
      return about(symbol, `enum member ${symbol.name} is named nowhere`);
    case CODE.unusedTypeParameter:
      return about(
        symbol,
        `type parameter ${symbol.name} is named in neither its signature nor its body`,
      );
    case CODE.fileNeverImported: {
      const name = displayName(symbol.position.path);
      return {
        kind: "file",
        name,
        endLine: Math.max(symbol.endLine, 1),
        message: `no import reaches file ${name} and no root names it or a declaration in it`,
        referenced: `only code that is itself dead imports file ${name}, and no root names it or a declaration in it`,
      };
    }
    default: {
      const narrower = NARROWER.get(code);
      return narrower === undefined
        ? undefined
        : about(
            symbol,
            `exported ${subject} is referenced only inside the ${narrower} that declares it`,
            undefined,
            { narrowerVisibility: narrower },
          );
    }
  }
}

/**
 * The type parameters of one member's declaring type that only the member names, which
 * deleting the member leaves unused.
 */
function parametersOnlyNamedBy(s: Subjects, member: InventorySymbol): readonly string[] {
  const namedBy = s.namedBy();
  return s.union.symbols
    .filter((symbol) => {
      const from = namedBy.get(symbol.id);
      return (
        symbol.kind === "type-parameter" &&
        symbol.parent === member.parent &&
        from?.size === 1 &&
        from.has(member.id)
      );
    })
    .map((symbol) => symbol.name);
}

/**
 * How a write-only finding reads, the type parameters and imports its deletion with its
 * writes leaves unused included.
 */
export function writeOnlySpelling(input: EmitterInput, written: WrittenSubject): Spelled {
  const s = subjectsOf(input);
  const { symbol, held } = written;
  const writes = held.writes.length === 1 ? "once" : `at ${String(held.writes.length)} positions`;
  const read = input.stores.readInTests.has(symbol.id) ? "read only from test files" : "never read";
  const cascade = [
    ...parametersOnlyNamedBy(s, symbol).map((name) => `type parameter ${name}`),
    ...[...held.alone].sort(bytewise).map((name) => `import ${name}`),
  ];
  const message = `${visibilityWord(symbol)}${named(symbol)} is written ${writes} and ${read}`;
  return about(
    symbol,
    cascade.length === 0
      ? message
      : `${message}, and deleting it with its writes deletes ${cascade.join(" and ")} too`,
    undefined,
    { writePositions: held.writes },
  );
}

/** How a finding about an import binding its file never reads reads. */
export function importSpelling(name: string, endLine: number): Spelled {
  return {
    kind: "import",
    name,
    endLine,
    message: `import binding ${name} is never read in its file`,
  };
}

/** How a finding about a file no project of a complete matrix builds reads. */
export function neverBuiltSpelling(
  path: string,
  endLine: number,
  configurations: readonly string[],
): Spelled {
  const name = displayName(path);
  return {
    kind: "file",
    name,
    endLine: Math.max(endLine, 1),
    message: `no project of the build matrix includes file ${name} (${configurations.join(", ")})`,
  };
}

/** How a finding about a declared dependency nothing needs reads. */
export function dependencySpelling(name: string, section: string, endLine: number): Spelled {
  const shown = displayName(name);
  const words = SECTION_WORDS[section] ?? section;
  return {
    kind: "dependency",
    name: shown,
    endLine,
    message: `no import in the target needs the declared ${words} ${shown}`,
    referenced: `only code that is itself dead uses the declared ${words} ${shown}`,
    details: { dependencyClass: section as DependencySection },
  };
}

/** A position as the graph's finding details spell it. */
function position(at: SpanPosition): RecordValue {
  return { path: at.path, line: at.line, column: at.column, end_line: at.endLine };
}

/** A spelling as a candidate record's `finding`, its strings named by `name`. */
export function encodeSpelling(spelled: Spelled, name: (text: string) => number): RecordValue {
  const d = spelled.details;
  const details: Record<string, RecordValue> = {
    ...(d?.narrowerVisibility === undefined ? {} : { narrower_visibility: d.narrowerVisibility }),
    ...(d?.dependencyClass === undefined ? {} : { dependency_class: d.dependencyClass }),
    ...(d?.implementations === undefined || d.implementations.length === 0
      ? {}
      : {
          implementations: d.implementations.map((one) => ({
            ref: one.ref,
            name: one.name,
            position: position(one.position),
          })),
        }),
    ...(d?.writePositions === undefined || d.writePositions.length === 0
      ? {}
      : { write_positions: d.writePositions.map(position) }),
    ...(d?.removesLastUseOf === undefined || d.removesLastUseOf.length === 0
      ? {}
      : { removes_last_use_of: d.removesLastUseOf }),
  };
  return {
    kind: spelled.kind,
    name: name(spelled.name),
    end_line: spelled.endLine,
    message: name(spelled.message),
    ...(spelled.referenced === undefined ? {} : { referenced: name(spelled.referenced) }),
    ...(Object.keys(details).length === 0 ? {} : { details }),
  };
}
