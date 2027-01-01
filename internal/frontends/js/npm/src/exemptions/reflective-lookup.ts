/**
 * The reflective-lookup class: a member is held back, at the lowest confidence, when
 * a string literal equal to its name is the key of an element access or the property
 * key of a `Reflect.get`, `Reflect.set` or `Reflect.has` call, because the member is
 * then read by a name the program computes nowhere the reference pass can follow.
 *
 * The evidence is a string beside a lookup rather than a type relation, so the
 * string reaches every member of that name on any type, static members included,
 * and every record names the string's own position. A key that is not literal text
 * holds nothing back: a computed name is the case no exact rule serves. `Reflect` is
 * the global one only: a local declaration of that name is a different object. An
 * element access through a receiver whose type declares a string index signature, and is
 * not `any`, reads that signature and holds nothing back.
 *
 * A call that is handed a string beside a value may read the member of that name off the
 * value, as a decorator applied by hand does, so the member of the value's type is held
 * back too.
 */

import {
  isCallExpression,
  isElementAccessExpression,
  isIdentifier,
  isNoSubstitutionTemplateLiteral,
  isPropertyAccessExpression,
  isSpreadElement,
  isStringLiteral,
  type Node,
  type SourceFile,
} from "@typescript/native/ast";
import type { DetectorInput, Evidence } from "./lifecycle.ts";
import { aliasChains } from "../alias-chain.ts";
import { readsAMapping } from "../element-access.ts";
import { memberNames } from "../member-names.ts";
import { renderPosition } from "../position.ts";
import { parenthesesRemoved } from "../unwrap.ts";

/** The `Reflect` methods whose second argument is a property key. */
const REFLECT_KEYED: ReadonlySet<string> = new Set(["get", "set", "has"]);

/** One literal key at one lookup, and how the lookup is spelled in a record. */
interface Lookup {
  readonly key: Node;
  readonly name: string;
  readonly callee: string;
  /** The `Reflect` the call names, where the lookup is a `Reflect` call. */
  readonly reflect: Node | undefined;
  /** The expression an element access reads from, where the lookup is one. */
  readonly receiver: Node | undefined;
}

/** The text one key denotes, where it is literal text. */
function literalText(node: Node | undefined): string | undefined {
  const key = node === undefined ? undefined : parenthesesRemoved(node);
  if (key !== undefined && (isStringLiteral(key) || isNoSubstitutionTemplateLiteral(key))) {
    return key.text;
  }
  return undefined;
}

/** Every lookup one file writes with a literal key, in source order. */
function lookupsOf(file: SourceFile): readonly Lookup[] {
  const found: Lookup[] = [];
  const visit = (node: Node): void => {
    if (isElementAccessExpression(node)) {
      const name = literalText(node.argumentExpression);
      if (name !== undefined) {
        found.push({
          key: node.argumentExpression,
          name,
          callee: `[${JSON.stringify(name)}]`,
          reflect: undefined,
          receiver: node.expression,
        });
      }
    } else if (isCallExpression(node) && isPropertyAccessExpression(node.expression)) {
      const target = node.expression.expression;
      const method = node.expression.name;
      const key = node.arguments[1];
      const name = literalText(key);
      if (
        isIdentifier(target) &&
        target.text === "Reflect" &&
        isIdentifier(method) &&
        REFLECT_KEYED.has(method.text) &&
        key !== undefined &&
        name !== undefined
      ) {
        found.push({
          key,
          name,
          callee: `Reflect.${method.text}`,
          reflect: target,
          receiver: undefined,
        });
      }
    }
    node.forEachChild(visit);
  };
  file.forEachChild(visit);
  return found;
}

/**
 * The reflective-lookup detector: every member whose name a literal key of a lookup
 * spells, recorded at the key.
 */
export function reflectiveLookup<Brand>(input: DetectorInput<Brand>): readonly Evidence[] {
  const { project, held, targetRoot } = input;
  const files = project.ownSourceFiles();
  const lookups = files.flatMap(lookupsOf);
  const members = memberNames(files, held);

  // Whether each written `Reflect` is the global one, asked in one batch: a name
  // declared only in the project's own files shadows it, and an augmentation of the
  // global merges into it, which keeps the library's declaration.
  const ownFiles = project.ownPaths();
  const reflects = lookups.flatMap((lookup) =>
    lookup.reflect === undefined ? [] : [lookup.reflect],
  );
  const global = new Set<Node>();
  if (reflects.length > 0) {
    project.symbolsAt(reflects.map((node) => project.handle(node))).forEach((symbol, index) => {
      const node = reflects[index];
      const isGlobal =
        symbol !== undefined &&
        (symbol.declarations.length === 0 ||
          symbol.declarations.some((declaration) => !ownFiles.has(declaration.path)));
      if (node !== undefined && isGlobal) {
        global.add(node);
      }
    });
  }

  // An element access through a receiver that maps every string key to one value type
  // reads that mapping rather than a member, asked in one batch.
  const receivers = lookups.flatMap((lookup) =>
    lookup.receiver === undefined ? [] : [lookup.receiver],
  );
  const mapped = new Set<Node>();
  project.queries.typesAt(receivers).forEach((type, index) => {
    const receiver = receivers[index];
    if (receiver !== undefined && type !== undefined && readsAMapping(project.queries, type)) {
      mapped.add(receiver);
    }
  });

  const found: Evidence[] = namedBeside(input, members, new Set(lookups.map(({ key }) => key)));
  for (const lookup of lookups) {
    if (lookup.reflect !== undefined && !global.has(lookup.reflect)) {
      continue;
    }
    if (lookup.receiver !== undefined && mapped.has(lookup.receiver)) {
      continue;
    }
    const site = renderPosition(lookup.key.getSourceFile(), targetRoot, lookup.key.getStart());
    for (const member of members.get(lookup.name) ?? []) {
      found.push({ id: member.id, detail: `looked up by ${lookup.callee}`, site });
    }
  }
  return found;
}

/** The members of a value's type a call names by a text it is handed beside the value, recorded at the text. */
function namedBeside<Brand>(
  { project, held, sites, targetRoot }: DetectorInput<Brand>,
  members: ReadonlyMap<string, unknown>,
  lookedUp: ReadonlySet<Node>,
): Evidence[] {
  const named = sites.calls.flatMap(({ call }) => {
    const handed = call.arguments.filter((one) => !isSpreadElement(one));
    const values = handed.filter((one) => literalText(one) === undefined);
    return values.length === 0
      ? []
      : handed.flatMap((text) => {
          const name = literalText(text);
          return name !== undefined && members.has(name) && !lookedUp.has(text)
            ? [{ call, text, name, values }]
            : [];
        });
  });
  const { queries } = project;
  const own = project.ownPaths();
  // A function of the target shows in its body what it does with a name.
  const signatures = queries.resolvedSignatures(named.map(({ call }) => call));
  const asked = named.filter((_one, at) => {
    const declaration = signatures[at]?.declaration;
    return declaration === undefined || !own.has(declaration.path);
  });
  const types = queries.typesAt(asked.flatMap(({ values }) => values)).values();
  const chains = asked.length === 0 ? undefined : aliasChains(project, held);
  return asked.flatMap(({ text, name, values }) => {
    const site = renderPosition(text.getSourceFile(), targetRoot, text.getStart());
    return values
      .flatMap(() => types.next().value ?? [])
      .flatMap((type) => queries.constituents(type))
      .flatMap((type) => queries.propertiesOf(type))
      .filter((property) => property.name === name)
      .flatMap((property) => chains?.declarationsOf(property) ?? [])
      .map((id) => ({ id, detail: `named by ${JSON.stringify(name)} beside its object`, site }));
  });
}
