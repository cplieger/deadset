/**
 * The one way the analysis asks a project's checker anything. A question the compiler
 * server panics on ends the run (program.33), so no caller meets a missing answer; a batch it
 * panics on is asked again in parts, so the failure names the one question that fails alone.
 * Questions of one accessor about many locations go out together, through the array
 * form where it has one and otherwise as one batch, one round trip per capped run.
 */

import { isIdentifier, type Expression, type Node, type SourceFile } from "@typescript/native/ast";
import {
  IndexKind,
  type APIRequestGenerator,
  type Checker,
  type IndexInfo,
  type JSDocTagInfo,
  type Signature,
  type SignatureKind,
  type SymbolFlags,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import { canonicalSymbols, canonicalTable, canonicalTypes } from "./canonical-order.ts";
import { failureExit, productFault } from "./failure.ts";
import { startLine, writtenOffset } from "./position.ts";
import { PRODUCT } from "./product.ts";

/** The most locations one batched request asks about, so one answer's size stays bounded. */
export const DEFAULT_BATCH_CAP = 4096;

/**
 * Whether one failure is the server's report that a question panicked. The server
 * recovers the panic and answers the question with its text, so the session survives it
 * and the question can be found; any other failure is a closed channel or a fault.
 */
function panicked(error: unknown): error is Error {
  return error instanceof Error && error.message.startsWith("panic:");
}

/** Runs many questions in one round trip, answering each in order. */
export type Batch = <T>(questions: readonly APIRequestGenerator<T>[]) => T[];

/**
 * Puts one question to the checker, by its accessor's name and the locations it asks
 * about, and answers what it answers.
 */
type Ask = <T>(accessor: string, locations: () => readonly string[], question: () => T) => T;

const ASK_DIRECTLY: Ask = (_accessor, _locations, question) => question();

/**
 * What a question is asked about, as a failure names it. A type or a signature has no place of
 * its own, so it is named by the last node a question was asked about.
 */
type Subject = Node | TSSymbol | Type | string;

const A_SIGNATURE = "a signature";
const A_PROGRAM = "the whole program";

const itself = <T>(item: T): T => item;

function isNode(subject: Subject): subject is Node {
  return typeof subject === "object" && "getSourceFile" in subject;
}

/** One assignability question. */
interface Assignability {
  readonly source: Type;
  readonly target: Type;
}

/**
 * Each type's properties, asked of the checker once per type for every pass that shares
 * the tables: the client keeps a type's properties once fetched, so a second pass asking
 * for the same type makes no request, and only the first ask is counted as one.
 */
export interface PropertyTables {
  /** One type's properties, and whether this call was the one that asked for them. */
  of(type: Type): { readonly properties: readonly TSSymbol[]; readonly asked: boolean };
}

/** The property tables over one project's questions. */
export function propertyTables(queries: Pick<Queries, "propertiesOf">): PropertyTables {
  const held = new Map<number, readonly TSSymbol[]>();
  return {
    of: (type) => {
      const known = held.get(type.id);
      if (known !== undefined) {
        return { properties: known, asked: false };
      }
      const properties = queries.propertiesOf(type);
      held.set(type.id, properties);
      return { properties, asked: true };
    },
  };
}

/** The questions one project's analysis asks, each guarded. */
export interface Queries {
  /** The symbol each node resolves to. */
  symbolsAt(nodes: readonly Node[], cap?: number): (TSSymbol | undefined)[];
  /** The symbol one identifier names by name lookup at its position; nothing for another node. */
  resolvedSymbol(node: Node): TSSymbol | undefined;
  /** The symbol the value of one shorthand property assignment names. */
  shorthandValue(node: Node): TSSymbol | undefined;
  /** The symbol one alias names, one link along. */
  immediateAliased(symbol: TSSymbol): TSSymbol | undefined;
  /** The symbol at the end of one alias's chain. */
  aliased(symbol: TSSymbol): TSSymbol;
  resolveName(
    name: string,
    meaning: SymbolFlags,
    location: Node | undefined,
    excludeGlobals: boolean,
  ): TSSymbol | undefined;
  /** A module's exports, in canonical order (canonical-order.ts), as every symbol list here is. */
  exportsOfModule(module: TSSymbol): readonly TSSymbol[];
  /** Every symbol of `meaning` visible at one node, globals included. */
  symbolsInScope(node: Node, meaning: SymbolFlags): readonly TSSymbol[];
  /** One symbol's member table, its entries in canonical order. */
  membersOf(symbol: TSSymbol): ReadonlyMap<string, TSSymbol>;
  /** One symbol's export table, its entries in canonical order. */
  exportsOf(symbol: TSSymbol): ReadonlyMap<string, TSSymbol>;
  /** The symbol that declares one symbol as a member. */
  parentOf(symbol: TSSymbol): TSSymbol | undefined;
  /** The documentation tags of each symbol. */
  jsDocTags(symbols: readonly TSSymbol[], cap?: number): (readonly JSDocTagInfo[])[];
  /** The type at each node. */
  typesAt(nodes: readonly Node[], cap?: number): (Type | undefined)[];
  typeAt(node: Node): Type | undefined;
  /** The type of each symbol. */
  typesOfSymbols(symbols: readonly TSSymbol[], cap?: number): (Type | undefined)[];
  typeOfSymbol(symbol: TSSymbol): Type | undefined;
  declaredTypeOf(symbol: TSSymbol): Type;
  /** The type each value position expects. */
  contextualTypes(nodes: readonly Expression[], cap?: number): (Type | undefined)[];
  /** A type's properties, in canonical order. */
  propertiesOf(type: Type): readonly TSSymbol[];
  indexInfosOf(type: Type): readonly IndexInfo[];
  /** The type arguments of a type reference; none for another type. */
  typeArguments(type: Type): readonly Type[];
  nonNullable(type: Type): Type;
  isArray(type: Type): boolean;
  /** Whether each source is assignable to its target. */
  assignableEach(pairs: readonly Assignability[], cap?: number): boolean[];
  /** The base types of a class or an interface, in canonical order; none for another type. */
  baseTypes(type: Type): readonly Type[];
  /** The constituents of a union or an intersection; the type itself for another type. */
  constituents(type: Type): readonly Type[];
  /** The generic type a type reference instantiates; the type itself for another type. */
  targetOf(type: Type): Type;
  /** The constraint of a type parameter, where it declares one; none for another type. */
  constraintOf(type: Type): Type | undefined;
  /**
   * The type a type the checker leaves generic is at most, its constraints resolved, such
   * as a type parameter, an indexed access, a generic tuple or a union of them; none for
   * an object type that is not generic.
   */
  baseConstraintOf(type: Type): Type | undefined;
  /** The object and the index of an indexed-access type; none for another type. */
  indexedAccessOf(type: Type): { readonly object: Type; readonly index: Type } | undefined;
  /**
   * The types one type is spelled from besides its constituents, type arguments and members:
   * a type parameter's constraint and default, a conditional's check, extends, true
   * and false types, a mapped type's constraint, name and template, an indexed access's
   * object and index, the operand of `keyof` or of a string mapping, a template literal's
   * spans and a substitution's base and constraint. None for another type.
   */
  partsOf(type: Type): readonly Type[];
  /** The type parameters of a signature, its `this` parameter's type and its predicate's type. */
  signaturePartsOf(signature: Signature): readonly Type[];
  /** The symbol a type is declared by. */
  symbolOfType(type: Type): TSSymbol | undefined;
  /** The type alias a type was instantiated from, where it was. */
  aliasSymbolOf(type: Type): TSSymbol | undefined;
  /** The type arguments the alias a type was instantiated from was given. */
  aliasArgumentsOf(type: Type): readonly Type[];
  signaturesOf(type: Type, kind: SignatureKind): readonly Signature[];
  resolvedSignature(node: Node): Signature | undefined;
  /** The signature each call-like node resolves to. */
  resolvedSignatures(nodes: readonly Node[], cap?: number): (Signature | undefined)[];
  parameterType(signature: Signature, index: number): Type | undefined;
  /** The generic signature an instantiated one instantiates; none for another signature. */
  genericOf(signature: Signature): Signature | undefined;
  /** What a call gives each type parameter of the signature it resolved to, in their order. */
  argumentsOf(signature: Signature): readonly Type[];
  /** The type of the parameter an argument at one position binds, a rest element's included. */
  typeAtPosition(signature: Signature, index: number): Type;
  /**
   * The type of a signature's rest parameter: an array, a tuple, or another type such as
   * a type parameter or a union of tuples; none where it has none.
   */
  restTypeOf(signature: Signature): Type | undefined;
  /**
   * The type a number index of a type reads, which holds every element type of an array,
   * a tuple or an array-like interface; none where the type has no number index.
   */
  numberIndexOf(type: Type): Type | undefined;
  /** The type of one named property of a type, its apparent members included; none where it has none. */
  propertyTypeOf(type: Type, name: string): Type | undefined;
  signatureOf(declaration: Node): Signature | undefined;
  returnTypeOf(signature: Signature): Type | undefined;
  typeToString(type: Type): string;
  /**
   * What `question` answers about every file of the program at once. Where the checker fails on
   * it, each of `files` is asked about alone, so the failure names the file at fault.
   */
  overFiles<T>(
    accessor: string,
    files: readonly SourceFile[],
    question: (file?: SourceFile) => T,
  ): T;
}

/** How to read the types one type is spelled from, as {@link Queries.partsOf} names them. */
function partQuestion(type: Type): (() => readonly (Type | undefined)[]) | undefined {
  if (type.isTypeParameter()) {
    return () => [type.getConstraint(), type.getDefault()];
  }
  if (type.isConditionalType()) {
    return () => [
      type.getCheckType(),
      type.getExtendsType(),
      type.getTrueType(),
      type.getFalseType(),
    ];
  }
  if (type.isMappedType()) {
    return () => [type.getConstraintType(), type.getNameType(), type.getTemplateType()];
  }
  if (type.isIndexedAccessType()) {
    return () => [type.getObjectType(), type.getIndexType()];
  }
  if (type.isIndexType() || type.isStringMappingType()) {
    return () => [type.getTarget()];
  }
  if (type.isTemplateLiteralType()) {
    return () => type.getTypes();
  }
  if (type.isSubstitutionType()) {
    return () => [type.getBaseType(), type.getConstraint()];
  }
  return undefined;
}

/**
 * The guarded questions over one project's checker. `configFile` names the project in a
 * failure, `batch` sends many questions in one round trip, and every question is put
 * through `ask`.
 */
export function queriesOf(
  checker: Checker,
  configFile: string,
  batch: Batch,
  ask: Ask = ASK_DIRECTLY,
): Queries {
  /** The last node a question was asked about: the nearest place to a type, which has none. */
  let near: Node | undefined;
  /** A type by the symbol that declares it, where the server still says which that is. */
  const declaredType = (type: Type): string => {
    try {
      const symbol = type.getSymbol();
      const path = symbol?.declarations[0]?.path;
      return symbol === undefined || path === undefined
        ? "a type"
        : `the type ${symbol.name} of ${path}`;
    } catch {
      return "a type";
    }
  };
  const place = (subject: Subject): string => {
    if (isNode(subject)) {
      const file = subject.getSourceFile();
      return `${file.fileName}:${String(startLine(file, writtenOffset(file, subject.pos)))}`;
    }
    if (typeof subject === "object" && "declarations" in subject) {
      return `the symbol ${subject.name} of ${subject.declarations[0]?.path ?? "no file"}`;
    }
    const what = typeof subject === "string" ? subject : declaredType(subject);
    return near === undefined || subject === A_PROGRAM ? what : `${what} met after ${place(near)}`;
  };

  /** The failure of the run a question the server panicked on is, any other error as it is. */
  const failed = (error: unknown, accessor: string, subject: Subject): unknown => {
    if (!panicked(error)) {
      return error;
    }
    const at = place(subject);
    // Every file is named by its absolute path.
    const advice = at.includes("/") ? "leave the file out of the compiler configuration, or " : "";
    return failureExit(
      "unanswered-question",
      `the type checker failed on ${accessor} for ${at} in the project ${configFile} (${error.message.split("\n", 1)[0] ?? ""}): ${advice}name the other languages alone with --languages, and report this line to the maintainers of ${PRODUCT}`,
    );
  };

  const one = <T>(accessor: string, subject: Subject, question: () => T): T => {
    near = isNode(subject) ? subject : near;
    try {
      return ask(accessor, () => [place(subject)], question);
    } catch (error: unknown) {
      throw failed(error, accessor, subject);
    }
  };

  /**
   * The answers to `question` about `items`, asked in runs of at most `cap`. A run the server
   * panics on is asked again as two halves, down to the one item that fails alone.
   */
  const many = <In, Out>(
    accessor: string,
    items: readonly In[],
    cap: number,
    subjectOf: (item: In) => Subject,
    question: (run: readonly In[]) => readonly Out[],
  ): Out[] => {
    const answers: Out[] = [];
    const settle = (run: readonly In[]): void => {
      const last = run.map(subjectOf).at(-1);
      if (last === undefined) {
        return;
      }
      near = isNode(last) ? last : near;
      try {
        const answered = ask(
          accessor,
          () => run.map((item) => place(subjectOf(item))),
          () => question(run),
        );
        if (answered.length !== run.length) {
          throw productFault(
            `got ${String(answered.length)} answers to ${String(run.length)} questions of ${accessor}`,
          );
        }
        answers.push(...answered);
      } catch (error: unknown) {
        if (!panicked(error) || run.length === 1) {
          throw failed(error, accessor, last);
        }
        const half = Math.ceil(run.length / 2);
        settle(run.slice(0, half));
        settle(run.slice(half));
      }
    };
    for (let from = 0; from < items.length; from += cap) {
      settle(items.slice(from, from + cap));
    }
    return answers;
  };

  const overFiles = <T>(
    accessor: string,
    files: readonly SourceFile[],
    question: (file?: SourceFile) => T,
  ): T => {
    try {
      return ask(
        accessor,
        () => [configFile],
        () => question(),
      );
    } catch (error: unknown) {
      if (panicked(error)) {
        for (const file of files) {
          one(accessor, file, () => question(file));
        }
      }
      throw failed(error, accessor, A_PROGRAM);
    }
  };

  /**
   * A question asked once per subject and index. The client gives one object per type, symbol
   * and signature and remembers only some of the answers about it, none of those asked here.
   */
  const once = <In extends object, Out, Index extends number>(
    question: (subject: In, index: Index) => Out,
  ): ((subject: In, index?: Index) => Out) => {
    const kept = new WeakMap<In, Out[]>();
    return (subject, index = 0 as Index) => {
      let answers = kept.get(subject);
      if (answers === undefined) {
        answers = [];
        kept.set(subject, answers);
      }
      if (!(index in answers)) {
        answers[index] = question(subject, index);
      }
      return answers[index] as Out;
    };
  };

  /** {@link many} for a question that takes one item, a run's questions in one round trip. */
  const each = <In, Out>(
    accessor: string,
    items: readonly In[],
    cap: number,
    subjectOf: (item: In) => Subject,
    question: (item: In) => APIRequestGenerator<Out>,
  ): Out[] => many(accessor, items, cap, subjectOf, (run) => batch(run.map(question)));

  return {
    symbolsAt: (nodes, cap = DEFAULT_BATCH_CAP) =>
      many("getSymbolAtLocation", nodes, cap, itself, (run) => checker.getSymbolAtLocation(run)),
    resolvedSymbol: (node) =>
      isIdentifier(node)
        ? one("getResolvedSymbol", node, () => checker.getResolvedSymbol(node))
        : undefined,
    shorthandValue: (node) =>
      one("getShorthandAssignmentValueSymbol", node, () =>
        checker.getShorthandAssignmentValueSymbol(node),
      ),
    immediateAliased: once((symbol) =>
      one("getImmediateAliasedSymbol", symbol, () => checker.getImmediateAliasedSymbol(symbol)),
    ),
    aliased: once((symbol) =>
      one("getAliasedSymbol", symbol, () => checker.getAliasedSymbol(symbol)),
    ),
    resolveName: (name, meaning, location, excludeGlobals) =>
      one("resolveName", location ?? `the name ${name}`, () =>
        checker.resolveName(name, meaning, location, excludeGlobals),
      ),
    exportsOfModule: (module) =>
      canonicalSymbols(one("getExportsOfModule", module, () => checker.getExportsOfModule(module))),
    symbolsInScope: (node, meaning) =>
      canonicalSymbols(
        one("getSymbolsInScope", node, () => checker.getSymbolsInScope(node, meaning)),
      ),
    membersOf: (symbol) => canonicalTable(one("getMembers", symbol, () => symbol.getMembers())),
    exportsOf: (symbol) => canonicalTable(one("getExports", symbol, () => symbol.getExports())),
    parentOf: (symbol) => one("getParent", symbol, () => symbol.getParent()),
    jsDocTags: (symbols, cap = DEFAULT_BATCH_CAP) =>
      each("getJsDocTags", symbols, cap, itself, (symbol) => symbol.getJsDocTags.gen(checker)),
    typesAt: (nodes, cap = DEFAULT_BATCH_CAP) =>
      many("getTypeAtLocation", nodes, cap, itself, (run) => checker.getTypeAtLocation(run)),
    typeAt: (node) => one("getTypeAtLocation", node, () => checker.getTypeAtLocation(node)),
    typesOfSymbols: (symbols, cap = DEFAULT_BATCH_CAP) =>
      many("getTypeOfSymbol", symbols, cap, itself, (run) => checker.getTypeOfSymbol(run)),
    typeOfSymbol: (symbol) => one("getTypeOfSymbol", symbol, () => checker.getTypeOfSymbol(symbol)),
    declaredTypeOf: (symbol) =>
      one("getDeclaredTypeOfSymbol", symbol, () => checker.getDeclaredTypeOfSymbol(symbol)),
    contextualTypes: (nodes, cap = DEFAULT_BATCH_CAP) =>
      each("getContextualType", nodes, cap, itself, (node) => checker.getContextualType.gen(node)),
    propertiesOf: (type) =>
      canonicalSymbols(one("getPropertiesOfType", type, () => checker.getPropertiesOfType(type))),
    indexInfosOf: (type) =>
      one("getIndexInfosOfType", type, () => checker.getIndexInfosOfType(type)),
    typeArguments: once((type) =>
      type.isTypeReference()
        ? one("getTypeArguments", type, () => checker.getTypeArguments(type))
        : [],
    ),
    nonNullable: (type) => one("getNonNullableType", type, () => checker.getNonNullableType(type)),
    isArray: once((type) => one("isArrayType", type, () => checker.isArrayType(type))),
    assignableEach: (pairs, cap = DEFAULT_BATCH_CAP) =>
      each(
        "isTypeAssignableTo",
        pairs,
        cap,
        (pair) => pair.source,
        (pair) => checker.isTypeAssignableTo.gen(pair.source, pair.target),
      ),
    baseTypes: (type) => {
      const bases = type.isClassOrInterface()
        ? one("getBaseTypes", type, () => checker.getBaseTypes(type))
        : [];
      return bases.length < 2
        ? bases
        : canonicalTypes(bases, (base) => one("getSymbol", base, () => base.getSymbol()));
    },
    constituents: (type) =>
      type.isUnionType() || type.isIntersectionType()
        ? one("getTypes", type, () => type.getTypes())
        : [type],
    targetOf: (type) =>
      type.isTypeReference() ? one("getTarget", type, () => type.getTarget()) : type,
    constraintOf: (type) =>
      type.isTypeParameter() ? one("getConstraint", type, () => type.getConstraint()) : undefined,
    baseConstraintOf: once((type) =>
      one("getBaseConstraintOfType", type, () => checker.getBaseConstraintOfType(type)),
    ),
    indexedAccessOf: (type) =>
      type.isIndexedAccessType()
        ? {
            object: one("getObjectType", type, () => type.getObjectType()),
            index: one("getIndexType", type, () => type.getIndexType()),
          }
        : undefined,
    partsOf: (type) => {
      const parts = partQuestion(type);
      return parts === undefined
        ? []
        : one("getParts", type, () => parts().filter((part) => part !== undefined));
    },
    signaturePartsOf: once((signature) =>
      one("getSignatureParts", A_SIGNATURE, () => {
        const self =
          signature.thisParameter === undefined ? undefined : signature.getThisParameter();
        return [
          ...((signature.typeParameters ?? []).length === 0 ? [] : signature.getTypeParameters()),
          self === undefined ? undefined : checker.getTypeOfSymbol(self),
          checker.getTypePredicateOfSignature(signature)?.type,
        ].filter((part) => part !== undefined);
      }),
    ),
    symbolOfType: (type) => one("getSymbol", type, () => type.getSymbol()),
    aliasSymbolOf: (type) => one("getAliasSymbol", type, () => type.getAliasSymbol()),
    aliasArgumentsOf: (type) =>
      // The type object reports whether the alias was given arguments, so a type without
      // them asks nothing.
      ((type as { readonly aliasTypeArguments?: readonly number[] }).aliasTypeArguments ?? [])
        .length === 0
        ? []
        : one("getAliasTypeArguments", type, () => type.getAliasTypeArguments()),
    signaturesOf: once((type, kind) =>
      one("getSignaturesOfType", type, () => {
        try {
          return checker.getSignaturesOfType(type, kind);
        } catch (error: unknown) {
          // The server panics on the signature it makes up to check a decorator against
          // (https://github.com/microsoft/TypeScript/issues/64863). An object type a file
          // writes has a symbol, so no signature of the program is lost with it.
          if (panicked(error) && type.isObjectType() && type.getSymbol() === undefined) {
            return [];
          }
          throw error;
        }
      }),
    ),
    resolvedSignature: once((node) =>
      one("getResolvedSignature", node, () => checker.getResolvedSignature(node)),
    ),
    resolvedSignatures: (nodes, cap = DEFAULT_BATCH_CAP) =>
      each("getResolvedSignature", nodes, cap, itself, (node) =>
        checker.getResolvedSignature.gen(node),
      ),
    parameterType: once((signature, index) =>
      one("getParameterType", A_SIGNATURE, () => checker.getParameterType(signature, index)),
    ),
    genericOf: (signature) =>
      signature.target === undefined
        ? undefined
        : one("getTarget", A_SIGNATURE, () => signature.getTarget()),
    argumentsOf: (signature) =>
      one("getTypeArgumentsForResolvedSignature", A_SIGNATURE, () =>
        checker.getTypeArgumentsForResolvedSignature(signature),
      ),
    typeAtPosition: once((signature, index) =>
      one("getTypeParameterAtPosition", A_SIGNATURE, () =>
        signature.getTypeParameterAtPosition(index),
      ),
    ),
    restTypeOf: (signature) =>
      signature.hasRestParameter
        ? one("getTypeOfSymbol", A_SIGNATURE, () => {
            const rest = signature.getParameters().at(-1);
            return rest === undefined ? undefined : checker.getTypeOfSymbol(rest);
          })
        : undefined,
    numberIndexOf: (type) =>
      one("getIndexTypeOfType", type, () => checker.getIndexTypeOfType(type, IndexKind.Number)),
    propertyTypeOf: (type, name) =>
      one("getTypeOfPropertyOfType", type, () => checker.getTypeOfPropertyOfType(type, name)),
    signatureOf: (declaration) =>
      one("getSignatureFromDeclaration", declaration, () =>
        checker.getSignatureFromDeclaration(declaration),
      ),
    returnTypeOf: once((signature) =>
      one("getReturnTypeOfSignature", A_SIGNATURE, () =>
        checker.getReturnTypeOfSignature(signature),
      ),
    ),
    typeToString: (type) => one("typeToString", type, () => checker.typeToString(type)),
    overFiles,
  };
}
