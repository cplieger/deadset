/**
 * The uses contextual types make of the target's members, which no name node resolves to.
 * An object-literal property writes the member of its name on each constituent of the
 * literal's contextual type that declares one, and so does a property of a literal whose
 * type is inferred, where a value of that type reaches such a position. A value reaching a
 * position typed by another object type reads each of its members that type declares,
 * through array elements and the parameters and results of functions and constructors
 * too; a class instance there is the interface-satisfaction class's evidence instead.
 */

import {
  isClassDeclaration,
  isClassExpression,
  isComputedPropertyName,
  isGetAccessorDeclaration,
  isIdentifier,
  isMethodDeclaration,
  isMethodSignatureDeclaration,
  isNoSubstitutionTemplateLiteral,
  isNumericLiteral,
  isObjectLiteralExpression,
  isPropertyAssignment,
  isSetAccessorDeclaration,
  isShorthandPropertyAssignment,
  isSpreadAssignment,
  isStringLiteral,
  type Expression,
  type Node,
  type ObjectLiteralExpression,
} from "@typescript/native/ast";
import { SignatureKind, type NodeHandle, type Type } from "@typescript/native/sync";
import type { AliasChains } from "./alias-chain.ts";
import type { Inventory, SymbolKind } from "./inventory.ts";
import type { PropertyTables } from "./query.ts";
import { writtenKey } from "./property-keys.ts";
import type { ProjectView } from "./session.ts";
import { canonicalDeclarations } from "./canonical-order.ts";

/** The member kinds a contextual type writes and reads: data members and the members of object types. */
const MEMBER_KINDS: ReadonlySet<SymbolKind> = new Set(["type-member", "class-member"]);

/** One object literal a walk found, and the declaration it is written inside. */
export interface LiteralAt {
  readonly literal: ObjectLiteralExpression;
  readonly from: string;
}

/** One value handed to a position typed by its context, and the declaration it is written inside. */
export interface FlowAt {
  readonly value: Expression;
  readonly from: string;
}

/** One use the contextual types make: the node it is written at and the members it names. */
interface ContextualUse {
  readonly at: Node;
  readonly from: string;
  readonly ids: readonly string[];
}

/** What the contextual types of one project's literals and values use. */
interface ContextualUses {
  /** Each literal property that writes a member, by the property's node. */
  readonly writes: readonly ContextualUse[];
  /** Each value whose members a position typed by another object type reads. */
  readonly reads: readonly ContextualUse[];
}

/**
 * The name one literal property is written under: its literal text, or the computed name
 * node whose key the checker names, a unique symbol among them.
 */
function propertyName(
  property: Node,
): { node: Node; text: string } | { node: Node; text: undefined } | undefined {
  if (
    !isPropertyAssignment(property) &&
    !isShorthandPropertyAssignment(property) &&
    !isMethodDeclaration(property) &&
    !isGetAccessorDeclaration(property) &&
    !isSetAccessorDeclaration(property)
  ) {
    return undefined;
  }
  const name = property.name;
  if (isIdentifier(name) || isStringLiteral(name) || isNumericLiteral(name)) {
    return { node: name, text: name.text };
  }
  if (isComputedPropertyName(name)) {
    const key = name.expression;
    if (isStringLiteral(key) || isNumericLiteral(key) || isNoSubstitutionTemplateLiteral(key)) {
      return { node: name, text: key.text };
    }
    return { node: name, text: undefined };
  }
  return undefined;
}

/** The parameter and result types of one call or construct signature. */
interface Called {
  readonly kind: SignatureKind;
  readonly parameters: readonly (Type | undefined)[];
  readonly result: Type | undefined;
}

/** How many instantiations of one declaration a comparison follows into each other. */
const EXPANSIONS = 3;

/** The object types a comparison came through to the two it compares, outermost first. */
interface Above {
  readonly source: readonly Type[];
  readonly target: readonly Type[];
}

/** One object type a value is checked as, and the position's object types it is checked against. */
interface Checked {
  readonly source: Type;
  readonly targets: readonly Type[];
  /**
   * What the source is: a type whose members the target declares, which the position
   * reads; one declared outside the target, so code the analysis does not hold reads the
   * members of the target's types it declares; or an object literal's own type, whose
   * properties write the position's members of their names.
   */
  readonly sourceKind: "members" | "outside" | "literal";
}

/** One member of an object type, by the inventory's declarations and the checker's declaration handles. */
interface Member {
  readonly ids: readonly string[];
  /** The inventory's interface methods it is, which a position reads but no literal writes. */
  readonly methods: readonly string[];
  readonly handles: ReadonlySet<string>;
  /** Whether a declaration of it is in one of the target's own files. */
  readonly own: boolean;
  /** The checker's declarations of it in the target's own files. */
  readonly declarations: readonly NodeHandle[];
}

/**
 * Whether an object spread copies a member a declaration declares: a method, a method
 * signature and a class's accessor are no own data property of the value, while an
 * accessor of an interface or a type literal describes one. It is decided on the
 * declaration, because a mapped type over a class keeps the class's declarations on
 * plain property symbols.
 */
function copiedBySpread(node: Node): boolean {
  if (isMethodDeclaration(node) || isMethodSignatureDeclaration(node)) {
    return false;
  }
  return !(
    (isGetAccessorDeclaration(node) || isSetAccessorDeclaration(node)) &&
    (isClassDeclaration(node.parent) || isClassExpression(node.parent))
  );
}

/**
 * The contextual uses of one project's literals and values, asked in batches: one
 * contextual type per literal and per value whose type carries a member of the target,
 * one type per value, and each distinct type's properties once.
 */
export function contextualUses<Brand>(
  project: ProjectView<Brand>,
  held: Inventory,
  chains: AliasChains,
  literals: readonly LiteralAt[],
  flows: readonly FlowAt[],
  cap: number,
  properties: PropertyTables,
): ContextualUses {
  const queries = project.queries;
  const ownPaths = project.ownPaths();
  const kinds = new Map(held.symbols.map((symbol) => [symbol.id, symbol.kind]));
  const privateNames = new Set(
    held.symbols
      .filter((symbol) => symbol.visibility === "private-name")
      .map((symbol) => symbol.id),
  );

  const parts = new Map<number, readonly Type[]>();
  /** The object types one type is: itself, or its constituents at any depth. */
  const partsOf = (type: Type): readonly Type[] => {
    const known = parts.get(type.id);
    if (known !== undefined) {
      return known;
    }
    let found: readonly Type[] = [];
    if (type.isUnionType() || type.isIntersectionType()) {
      found = queries.constituents(type).flatMap(partsOf);
    } else if (type.isObjectType()) {
      found = [type];
    }
    parts.set(type.id, found);
    return found;
  };

  const tables = new Map<number, ReadonlyMap<string, Member>>();
  /**
   * The members one object type has, by escaped name, so a private member and a string key
   * of its text are two, and a member is found by its own key or by a written key's.
   */
  const membersOf = (type: Type): ReadonlyMap<string, Member> => {
    const known = tables.get(type.id);
    if (known !== undefined) {
      return known;
    }
    const table = new Map<string, Member>();
    const read = properties.of(type);
    for (const property of read.properties) {
      table.set(property.escapedName, {
        ids: chains
          .declarationsOf(property)
          .filter((id) => MEMBER_KINDS.has(kinds.get(id) ?? "file")),
        methods: chains
          .declarationsOf(property)
          .filter((id) => kinds.get(id) === "interface-method"),
        handles: new Set(
          canonicalDeclarations(property).map((handle) => `${handle.path}#${String(handle.index)}`),
        ),
        own: property.declarations.some((handle) => ownPaths.has(handle.path)),
        declarations: canonicalDeclarations(property).filter((handle) => ownPaths.has(handle.path)),
      });
    }
    tables.set(type.id, table);
    return table;
  };

  const writes: ContextualUse[] = [];
  const contexts = queries.contextualTypes(
    literals.map((one) => one.literal),
    cap,
  );
  // A computed name that is not literal text names the property the literal declares
  // under the checker's own key, which is how a type declares a member a unique symbol
  // keys: asked once, for the literals that have a contextual type.
  const computed = literals.flatMap(({ literal }, index) =>
    contexts[index] === undefined
      ? []
      : literal.properties.flatMap((property) => {
          const name = propertyName(property);
          return name !== undefined && name.text === undefined ? [name.node] : [];
        }),
  );
  const keys = new Map<Node, string>();
  (computed.length === 0
    ? []
    : project.symbolsAt(
        computed.map((node) => project.handle(node)),
        cap,
      )
  ).forEach((symbol, index) => {
    const node = computed[index];
    if (node !== undefined && symbol !== undefined) {
      keys.set(node, symbol.escapedName);
    }
  });
  literals.forEach(({ literal, from }, index) => {
    const context = contexts[index];
    if (context === undefined) {
      return;
    }
    const tablesOf = partsOf(context).map(membersOf);
    for (const property of literal.properties) {
      const name = propertyName(property);
      if (name === undefined) {
        continue;
      }
      const key = name.text === undefined ? keys.get(name.node) : writtenKey(name.text);
      if (key === undefined) {
        continue;
      }
      const ids = [...new Set(tablesOf.flatMap((table) => table.get(key)?.ids ?? []))];
      if (ids.length > 0) {
        writes.push({ at: name.node, from, ids });
      }
    }
  });

  const carried = flows.filter((flow) => !isObjectLiteralExpression(flow.value));
  const types = queries.typesAt(
    carried.map((flow) => flow.value),
    cap,
  );
  /** The members a position may read structurally: those of object types, not of classes. */
  const readable = (member: Member): readonly string[] => [
    ...member.ids.filter((id) => kinds.get(id) === "type-member"),
    ...member.methods,
  ];
  const carries = (part: Type): boolean =>
    [...membersOf(part).values()].some((member) => readable(member).length > 0);
  /** Whether an object type has members and declares none of them in the target. */
  const outside = (part: Type): boolean => {
    const members = [...membersOf(part).values()];
    return members.length > 0 && members.every((member) => !member.own);
  };

  const literalTypes = new Map<number, boolean>();
  /**
   * Whether an object type is an object literal's own, inferred where no contextual type
   * names it: every member a property an object literal of the target writes.
   */
  const literalTyped = (part: Type): boolean => {
    let known = literalTypes.get(part.id);
    if (known === undefined) {
      const members = [...membersOf(part).values()];
      known =
        members.length > 0 &&
        members.every(
          (member) =>
            member.ids.length === 0 &&
            member.declarations.length > 0 &&
            member.declarations.every((handle) => literalProperty(handle) !== undefined),
        );
      literalTypes.set(part.id, known);
    }
    return known;
  };
  /** The name node of the object literal property one declaration handle names, if it is one. */
  const literalProperty = (handle: NodeHandle): Node | undefined => {
    const node = project.declarationAt(handle)?.node;
    return node !== undefined &&
      (isPropertyAssignment(node) || isShorthandPropertyAssignment(node)) &&
      isObjectLiteralExpression(node.parent)
      ? node.name
      : undefined;
  };

  const elements = new Map<number, Type | undefined>();
  /** The element type of an array type, read once per type. */
  const elementOf = (type: Type): Type | undefined => {
    if (elements.has(type.id)) {
      return elements.get(type.id);
    }
    const element = queries.isArray(type) ? queries.typeArguments(type)[0] : undefined;
    elements.set(type.id, element);
    return element;
  };

  const argumentsOf = new Map<number, readonly Type[]>();
  /** The type arguments of an instantiation of a generic type, read once per type. */
  const typeArgumentsOf = (type: Type): readonly Type[] => {
    const known = argumentsOf.get(type.id);
    if (known !== undefined) {
      return known;
    }
    const found = queries.typeArguments(type);
    argumentsOf.set(type.id, found);
    return found;
  };

  const calls = new Map<number, readonly Called[]>();
  /**
   * The parameter and return types of each of a type's call signatures, or of each of its
   * construct signatures where it has no call signature, read once per type.
   */
  const callsOf = (type: Type): readonly Called[] => {
    const known = calls.get(type.id);
    if (known !== undefined) {
      return known;
    }
    let kind = SignatureKind.Call;
    let signatures = queries.signaturesOf(type, kind);
    if (signatures.length === 0) {
      kind = SignatureKind.Construct;
      signatures = queries.signaturesOf(type, kind);
    }
    const called = signatures.map((signature): Called => ({
      kind,
      parameters: signature.parameters.map((_parameter, index) =>
        queries.parameterType(signature, index),
      ),
      result: queries.returnTypeOf(signature),
    }));
    calls.set(type.id, called);
    return called;
  };

  const symbols = new Map<number, number | undefined>();
  /** The id of the symbol that declares a type, read once per type. */
  const symbolOf = (type: Type): number | undefined => {
    if (!symbols.has(type.id)) {
      symbols.set(type.id, queries.symbolOfType(type)?.id);
    }
    return symbols.get(type.id);
  };
  /**
   * Whether a type is one more instantiation of a declaration the walk came through
   * `EXPANSIONS` times, each made after the one before it, as the checker tells a type that
   * expands without end from one written inside another of its kind.
   */
  const expands = (type: Type, above: readonly Type[]): boolean => {
    if (above.length < EXPANSIONS) {
      return false;
    }
    const symbol = symbolOf(type);
    let made = 0;
    let last = 0;
    for (const one of symbol === undefined ? [] : above) {
      if (one.id > last && symbolOf(one) === symbol) {
        made += 1;
        last = one.id;
      }
    }
    return made >= EXPANSIONS && type.id > last;
  };

  /**
   * Each object type a value of `source` is checked as against the object types of
   * `target`: the value's own, and through array elements, every pair of signatures
   * (parameters checked the other way, then results), which reads more than the overload
   * the checker picks, and the type arguments of two instantiations by place, as an array
   * reaches `Iterable<T>`. A source that is one of the target's own object types matches
   * it as it stands. Each pair is compared once, which ends the walk over a recursive type,
   * and a type whose signatures make new instantiations of it without end is followed to
   * its third, where the checker's own comparison stops.
   */
  const compared = (
    source: Type | undefined,
    target: Type | undefined,
    into: Checked[],
    seen: Set<string>,
    above: Above = { source: [], target: [] },
  ): void => {
    const key = `${String(source?.id)}>${String(target?.id)}`;
    if (source === undefined || target === undefined || source.id === target.id) {
      return;
    }
    if (seen.has(key)) {
      return;
    }
    seen.add(key);
    const targets = partsOf(target);
    const sources = partsOf(source).filter((one) => !targets.some((part) => part.id === one.id));
    for (const one of sources) {
      if (carries(one)) {
        into.push({ source: one, targets, sourceKind: "members" });
      } else if (outside(one)) {
        into.push({ source: one, targets, sourceKind: "outside" });
      } else if (literalTyped(one)) {
        into.push({ source: one, targets, sourceKind: "literal" });
      }
      const element = elementOf(one);
      const called = element === undefined ? callsOf(one) : [];
      const sourceArguments = typeArgumentsOf(one);
      for (const part of targets) {
        if (expands(one, above.source) || expands(part, above.target)) {
          continue;
        }
        const below: Above = {
          source: [...above.source, one],
          target: [...above.target, part],
        };
        const partElement = elementOf(part);
        if (element !== undefined && partElement !== undefined) {
          compared(element, partElement, into, seen, below);
          continue;
        }
        const targetArguments = typeArgumentsOf(part);
        // A defaulted trailing parameter, as `Iterable<T, TReturn, TNext>` has, leaves
        // the places two instantiations share comparable.
        sourceArguments.slice(0, targetArguments.length).forEach((argument, index) => {
          compared(argument, targetArguments[index], into, seen, below);
        });
        if (element !== undefined || called.length === 0) {
          continue;
        }
        for (const other of callsOf(part)) {
          for (const signature of called.filter((one) => one.kind === other.kind)) {
            other.parameters.forEach((parameter, index) => {
              compared(parameter, signature.parameters[index], into, seen, {
                source: below.target,
                target: below.source,
              });
            });
            compared(signature.result, other.result, into, seen, below);
          }
        }
      }
    }
  };

  /**
   * Whether a value of one type may carry a member a position reads, at any depth the
   * walk takes. A type met again on the way adds nothing its first visit did not.
   */
  const mayCarry = (type: Type, seen: Set<number> = new Set()): boolean => {
    if (seen.has(type.id)) {
      return false;
    }
    seen.add(type.id);
    return partsOf(type).some((part) => {
      if (carries(part) || outside(part) || literalTyped(part)) {
        return true;
      }
      const element = elementOf(part);
      if (element !== undefined) {
        return mayCarry(element, seen);
      }
      return callsOf(part).length > 0 || typeArgumentsOf(part).some((one) => mayCarry(one, seen));
    });
  };

  const sourced = carried.flatMap((flow, index) => {
    const type = types[index];
    return type === undefined || !mayCarry(type) ? [] : [{ flow, type }];
  });
  const positions = queries.contextualTypes(
    sourced.map((one) => one.flow.value),
    cap,
  );
  const reads: ContextualUse[] = [];
  // A literal property writes a position's members once, however many values carry it there.
  const carriedWrites = new Set<string>();
  sourced.forEach(({ flow, type }, index) => {
    const position = positions[index];
    if (position === undefined) {
      return;
    }
    const checked: Checked[] = [];
    compared(type, position, checked, new Set());
    const ids = new Set<string>();
    for (const { source, targets, sourceKind } of checked) {
      const tables = targets.map(membersOf);
      const sourceMembers = membersOf(source);
      if (sourceKind === "literal") {
        for (const [name, member] of sourceMembers) {
          const written = [...new Set(tables.flatMap((table) => table.get(name)?.ids ?? []))];
          for (const at of written.length === 0 ? [] : member.declarations) {
            const node = literalProperty(at);
            const key = `${at.path}#${String(at.index)}>${written.join(",")}`;
            if (node !== undefined && !carriedWrites.has(key)) {
              carriedWrites.add(key);
              writes.push({ at: node, from: flow.from, ids: written });
            }
          }
        }
        continue;
      }
      if (sourceKind === "outside") {
        for (const table of tables) {
          for (const [name, member] of table) {
            if (sourceMembers.has(name)) {
              member.ids.forEach((id) => ids.add(id));
            }
          }
        }
        continue;
      }
      for (const [name, member] of sourceMembers) {
        // A member the position shares with the source is no read of it. A member with no
        // declaration, as a mapped type over literal keys has, is never one it shares.
        const read = tables.some((table) => {
          const declared = table.get(name);
          return (
            declared !== undefined &&
            ![...declared.handles].some((handle) => member.handles.has(handle))
          );
        });
        if (read) {
          for (const id of readable(member)) {
            ids.add(id);
          }
        }
      }
    }
    if (ids.size > 0) {
      reads.push({ at: flow.value, from: flow.from, ids: [...ids] });
    }
  });
  const copies = new Map<Member, boolean>();
  /** Whether a spread copies the member: where any declaration of it declares data. */
  const copied = (member: Member): boolean => {
    let known = copies.get(member);
    if (known === undefined) {
      known = member.declarations.some((handle) => {
        const node = project.declarationAt(handle)?.node;
        return node === undefined || copiedBySpread(node);
      });
      copies.set(member, known);
    }
    return known;
  };
  const spreads = literals.flatMap(({ literal, from }) =>
    literal.properties.flatMap((property) =>
      isSpreadAssignment(property) ? [{ value: property.expression, from }] : [],
    ),
  );
  const spreadTypes = queries.typesAt(
    spreads.map((one) => one.value),
    cap,
  );
  spreads.forEach(({ value, from }, index) => {
    const type = spreadTypes[index];
    if (type === undefined) {
      return;
    }
    // A spread gets every own enumerable property, an overwritten key's getter included,
    // and no private name, which is no property
    // (https://tc39.es/ecma262/#sec-copydataproperties).
    const own = (member: Member, id: string): boolean => !privateNames.has(id) && copied(member);
    const ids = [
      ...new Set(
        partsOf(type).flatMap((part) =>
          [...membersOf(part).values()].flatMap((member) =>
            member.ids.filter((id) => own(member, id)),
          ),
        ),
      ),
    ];
    if (ids.length > 0) {
      reads.push({ at: value, from, ids });
    }
  });
  return { writes, reads };
}
