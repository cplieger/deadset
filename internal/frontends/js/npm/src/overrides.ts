/**
 * The overrides of the target's class members. A call through the base class runs the
 * override of whichever subclass the value is, so the base member references every
 * override. A member, static or not, overriding one of a class declared outside the target
 * at any depth of its `extends` chain, a library's interface-and-variable class such as
 * `Error` included, is used by outside code holding the value, so its own class references it.
 */

import {
  isClassDeclaration,
  isClassExpression,
  isExpressionWithTypeArguments,
  SyntaxKind,
  type HeritageClauseElement,
  type Node,
  type SourceFile,
} from "@typescript/native/ast";
import { memberComponent } from "./class-members.ts";
import { nodeKey, type InventorySymbol } from "./inventory.ts";
import { SymbolFlags, type Type } from "@typescript/native/sync";
import { keyName } from "./property-keys.ts";
import { nameComponent } from "./ref.ts";
import type { Read, ReadRule } from "./references/read-rule.ts";
import type { ProjectView } from "./session.ts";

/** The member kinds a subclass overrides. */
const OVERRIDABLE: ReadonlySet<string> = new Set(["method", "class-member"]);

/** One class with an `extends` clause, the clause's entry and the class's file. */
interface Extending {
  readonly node: Node;
  readonly file: SourceFile;
  readonly base: HeritageClauseElement;
}

/** What a class takes from a class declared outside the target: its instances' type and its own. */
interface OutsideBase {
  readonly instance: Type;
  readonly statics: Type | undefined;
}

/**
 * The reads each base class member makes of its overrides, for the classes of the target that
 * extend another class of the target, and each class makes of its members that override a
 * member of a class declared outside the target. A member a nearer base already overrides is
 * reached through that override. A private member is not overridden. Each read is placed at
 * the override.
 */
export const overrides: ReadRule = {
  start() {
    const extending: Extending[] = [];
    return {
      visit(node, { file }) {
        if (isClassDeclaration(node) || isClassExpression(node)) {
          const clause = node.heritageClauses?.find(
            (one) => one.token === SyntaxKind.ExtendsKeyword,
          );
          const base = clause?.types[0];
          if (base !== undefined) {
            extending.push({ node, file, base });
          }
        }
      },
      reads({ project, held, chains }) {
        const found: Read[] = [];
        const classes = extending.flatMap((one) => {
          const id = held.declarations.get(nodeKey(one.file, one.node));
          return id === undefined ? [] : [{ ...one, id }];
        });
        if (classes.length === 0) {
          return found;
        }
        const byId = new Map(held.symbols.map((symbol) => [symbol.id, symbol]));
        const members = new Map<string, Map<string, InventorySymbol>>();
        for (const symbol of held.symbols) {
          const component = memberComponent(symbol, byId);
          if (
            component === undefined ||
            !OVERRIDABLE.has(symbol.kind) ||
            symbol.visibility === "private" ||
            symbol.visibility === "private-name"
          ) {
            continue;
          }
          const own = members.get(symbol.parent) ?? new Map<string, InventorySymbol>();
          own.set(component, symbol);
          members.set(symbol.parent, own);
        }
        const bases = new Map<string, readonly string[]>();
        const outsideBases = new Map<string, readonly OutsideBase[]>();
        const fileOf = new Map(classes.map((one) => [one.id, one.file]));
        const own = project.ownPaths();
        const { queries } = project;
        // The type says what the clause extends however it is written: by a name, a variable
        // that holds a class, a member, or a call, whose class may be one of several.
        const instances = queries.typesAt(classes.map((one) => one.base));
        const constructors = queries.typesAt(
          classes.map(({ base }) => (isExpressionWithTypeArguments(base) ? base.expression : base)),
        );
        classes.forEach(({ id }, index) => {
          const inTarget = new Set<string>();
          const outside: OutsideBase[] = [];
          const pending = instances[index] === undefined ? [] : [instances[index]];
          const met = new Set<Type>();
          for (let next = pending.pop(); next !== undefined; next = pending.pop()) {
            if (met.has(next)) {
              continue;
            }
            met.add(next);
            const symbol = queries.symbolOfType(next);
            const held = (symbol === undefined ? [] : chains.chainOf(symbol))
              .map((target) => target.id)
              .filter((target) => byId.get(target)?.kind === "class" && target !== id);
            held.forEach((one) => inTarget.add(one));
            if (next.isIntersectionType() || next.isUnionType()) {
              pending.push(...queries.constituents(next));
            } else if (held.length > 0) {
              continue;
            } else if (symbol?.declarations.some((handle) => !own.has(handle.path)) === true) {
              outside.push({ instance: next, statics: constructors[index] });
            } else {
              // An interface of the target stands for what it extends.
              pending.push(...queries.baseTypes(queries.targetOf(next)));
            }
          }
          bases.set(id, [...inTarget]);
          outsideBases.set(id, outside);
        });

        /** The nearest member of one component the class or a class it extends declares. */
        const declaredAbove = (classId: string, component: string, seen: Set<string>): string[] => {
          if (seen.has(classId)) {
            return [];
          }
          seen.add(classId);
          const member = members.get(classId)?.get(component);
          if (member !== undefined) {
            return [member.id];
          }
          return (bases.get(classId) ?? []).flatMap((base) => declaredAbove(base, component, seen));
        };

        const read = (classId: string, from: string, member: InventorySymbol): void => {
          const file = fileOf.get(classId);
          if (file !== undefined) {
            found.push({
              from,
              to: member.id,
              file,
              at: member.position,
              use: "read",
              via: "override",
            });
          }
        };
        for (const [classId, names] of outsideMemberNames(project, bases, outsideBases)) {
          for (const [component, member] of members.get(classId) ?? []) {
            if (names.has(component)) {
              read(classId, classId, member);
            }
          }
        }
        for (const [classId, baseIds] of bases) {
          for (const [component, member] of members.get(classId) ?? []) {
            const seen = new Set([classId]);
            for (const base of baseIds.flatMap((one) => declaredAbove(one, component, seen))) {
              read(classId, base, member);
            }
          }
        }
        return found;
      },
    };
  },
};

/**
 * Per class of the target with a class declared outside the target in its `extends`
 * chain, the member components that outside class's instances and constructor carry, a
 * static one spelled as a static member's component is.
 */
function outsideMemberNames<Brand>(
  project: ProjectView<Brand>,
  bases: ReadonlyMap<string, readonly string[]>,
  outsideBases: ReadonlyMap<string, readonly OutsideBase[]>,
): ReadonlyMap<string, ReadonlySet<string>> {
  const direct = new Map<string, ReadonlySet<string>>();
  const error = errorType(project);
  for (const [classId, outside] of outsideBases) {
    const components = outside.flatMap(({ instance, statics }) => [
      ...namesOf(project, instance).map(nameComponent),
      ...(reaches(project, instance, error) ? ["toString"] : []),
      ...(statics === undefined ? [] : namesOf(project, statics)).map(
        (name) => `${nameComponent(name)}:static`,
      ),
    ]);
    if (components.length > 0) {
      direct.set(classId, new Set(components));
    }
  }
  const names = new Map<string, ReadonlySet<string>>();
  const above = (classId: string, seen: Set<string>): ReadonlySet<string> => {
    if (seen.has(classId)) {
      return new Set();
    }
    seen.add(classId);
    return new Set([
      ...(direct.get(classId) ?? []),
      ...(bases.get(classId) ?? []).flatMap((base) => [...above(base, seen)]),
    ]);
  };
  for (const classId of bases.keys()) {
    const found = above(classId, new Set());
    if (found.size > 0) {
      names.set(classId, found);
    }
  }
  return names;
}

/** The global `Error` instance type's identifier, where the program's library declares one. */
function errorType<Brand>(project: ProjectView<Brand>): number | undefined {
  const symbol = project.queries.resolveName("Error", SymbolFlags.Type, undefined, false);
  return symbol === undefined ? undefined : project.queries.declaredTypeOf(symbol).id;
}

/**
 * Whether one type is the `Error` instance type or extends it at any depth: the runtime
 * prints an error through its `toString`, a member the library's `Error` interface omits.
 */
function reaches<Brand>(
  project: ProjectView<Brand>,
  type: Type,
  target: number | undefined,
): boolean {
  const seen = new Set<number>();
  const pending = [type];
  for (let next = pending.pop(); next !== undefined; next = pending.pop()) {
    if (next.id === target) {
      return true;
    }
    if (!seen.has(next.id)) {
      seen.add(next.id);
      pending.push(...project.queries.baseTypes(next));
    }
  }
  return false;
}

/** The names of a type's properties other than its `#` members, whose names no subclass member shares. */
function namesOf<Brand>(project: ProjectView<Brand>, type: Type): readonly string[] {
  return project.queries.propertiesOf(type).flatMap((property) => keyName(property) ?? []);
}
