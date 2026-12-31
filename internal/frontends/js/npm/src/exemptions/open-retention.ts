/**
 * The open retention: every data member of every type of a project, because what a value
 * carries is not bounded by its static type, and whoever reads it by name reads them all.
 */

import {
  isGetAccessorDeclaration,
  isMethodSignatureDeclaration,
  isSetAccessorDeclaration,
  type Node,
} from "@typescript/native/ast";
import { nodeKey, type Inventory } from "../inventory.ts";
import type { ProjectView } from "../session.ts";
import type { Evidence } from "./lifecycle.ts";

/** The detail of every open retention record. */
const OPEN_DETAIL = "open: a value's static type does not bound the members it carries";

/**
 * The open retention (references-ts.41): every data member of every class, interface and
 * object type of the project, a class's properties, accessors and parameter properties and
 * an interface's or a type literal's property signatures and accessors, because a value's
 * static type does not bound the members its runtime object carries to an operation that
 * reads them by name. A `#private` member, which no such operation reaches, is no member
 * of it. Each record is written at its member and holds nothing live: the findings stage
 * withholds the member's own finding as an `allow` severity would.
 */
export function openRetention(project: ProjectView<unknown>, held: Inventory): readonly Evidence[] {
  const data = new Set(
    held.symbols
      .filter(
        (symbol) =>
          (symbol.kind === "class-member" || symbol.kind === "type-member") &&
          symbol.visibility !== "private-name",
      )
      .map((symbol) => symbol.id),
  );
  // A class's getter or setter is code a read or a store runs, which the write-only kind
  // never names, so the record says which members are such accessors. An interface's or a
  // type literal's accessor signature is a type member the write-only kind does report.
  const classMembers = new Set(
    held.symbols.filter((symbol) => symbol.kind === "class-member").map((symbol) => symbol.id),
  );
  const accessors = new Set<string>();
  for (const file of project.ownSourceFiles()) {
    const visit = (node: Node): void => {
      const id = held.declarations.get(nodeKey(file, node));
      if (id !== undefined && isMethodSignatureDeclaration(node)) {
        data.delete(id);
      } else if (
        id !== undefined &&
        classMembers.has(id) &&
        (isGetAccessorDeclaration(node) || isSetAccessorDeclaration(node))
      ) {
        accessors.add(id);
      }
      node.forEachChild(visit);
    };
    file.forEachChild(visit);
  }
  return held.symbols
    .filter((symbol) => data.has(symbol.id))
    .map((symbol) => ({
      id: symbol.id,
      detail: OPEN_DETAIL,
      site: symbol.position,
      open: { accessor: accessors.has(symbol.id) },
    }));
}
