/**
 * What each call of a project runs, and what each parameter it binds is typed: whether the
 * code is outside the analysis, whether it is a serializer, and the type of each place an
 * argument goes to, as its function declares it and as the call instantiates it.
 */

import {
  isAsExpression,
  isCallExpression,
  isClassDeclaration,
  isClassExpression,
  isInterfaceDeclaration,
  isPropertyDeclaration,
  isSatisfiesExpression,
  isSpreadElement,
  isTypeLiteralNode,
  isVariableDeclaration,
  NodeFlags,
  type CallExpression,
  type Expression,
  type NewExpression,
  type Node,
} from "@typescript/native/ast";
import {
  SignatureKind,
  SymbolFlags,
  type NodeHandle,
  type Signature,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import type { AliasChains } from "../alias-chain.ts";
import { typesAt } from "../class-members.ts";
import type { DeclarationEntry } from "../config.ts";
import { nameOf } from "../index/values.ts";
import { canonicalDeclarations } from "../canonical-order.ts";
import {
  names,
  namesADeclaration,
  resolveEntries,
  spelledEntry,
} from "../roots/configured-declarations.ts";
import type { ProjectView } from "../session.ts";
import { objectLiteralOf, parenthesesRemoved } from "../unwrap.ts";
import {
  layoutOf,
  placesIn,
  spansOf,
  type Layout,
  type Placed,
  type Span,
} from "./argument-places.ts";
import type { Invocation } from "./calls.ts";
import type { DetectorInput } from "./lifecycle.ts";
/** The serializer every run reads, whatever the configuration names. */
const JSON_STRINGIFY: DeclarationEntry = { global: "JSON.stringify" };

/**
 * The type any place of a signature's rest may take, the number index of the rest's type;
 * none where it has no rest or the type no number index.
 */
function restElementOf<Brand>(project: ProjectView<Brand>, signature: Signature): Type | undefined {
  const rest = project.queries.restTypeOf(signature);
  return rest === undefined ? undefined : project.queries.numberIndexOf(rest);
}

/**
 * The symbols of the interfaces and object types code of the analysis implements: those a
 * class's `implements` and `extends` clauses name, those an object literal is typed as by
 * a variable or property annotation or a `satisfies` or `as` expression, and every type
 * each of those extends. Read at the first call, which asks the checker.
 */
function implementedOwners<Brand>(
  project: ProjectView<Brand>,
  inAnalysis: (path: string) => boolean,
): () => ReadonlySet<number> {
  let owners: Set<number> | undefined;
  return () => {
    if (owners !== undefined) {
      return owners;
    }
    const found = new Set<number>();
    const queries = project.queries;
    const own = project.ownPaths();
    const files = [
      ...project.ownSourceFiles(),
      ...project.program
        .getSourceFileNames()
        .filter((name) => !own.has(name) && inAnalysis(name))
        .flatMap((name) => project.program.getSourceFile(name) ?? []),
    ];
    const naming: Node[] = [];
    const visit = (node: Node): void => {
      if (isClassDeclaration(node) || isClassExpression(node)) {
        naming.push(...(node.heritageClauses ?? []).flatMap((clause) => [...clause.types]));
      } else if (
        (isVariableDeclaration(node) || isPropertyDeclaration(node)) &&
        node.type !== undefined &&
        node.initializer !== undefined &&
        objectLiteralOf(node.initializer) !== undefined
      ) {
        naming.push(node.type);
      } else if (
        (isSatisfiesExpression(node) || isAsExpression(node)) &&
        objectLiteralOf(node.expression) !== undefined
      ) {
        naming.push(node.type);
      }
      node.forEachChild(visit);
    };
    for (const file of files) {
      file.forEachChild(visit);
    }
    const pending = typesAt(project, naming).filter((type) => type !== undefined);
    const seen = new Set<number>();
    for (let type = pending.pop(); type !== undefined; type = pending.pop()) {
      for (const part of queries.constituents(type)) {
        const target = queries.targetOf(part);
        if (!seen.has(target.id)) {
          seen.add(target.id);
          const symbol = queries.symbolOfType(target);
          if (symbol !== undefined) {
            found.add(symbol.id);
          }
          pending.push(...queries.baseTypes(target));
        }
      }
    }
    owners = found;
    return owners;
  };
}

/**
 * One signature a call binds its arguments to: the one the checker resolves for a direct
 * call, and each call signature of the value the method is read from for one through
 * `call`, `apply` or `bind`, whose resolved signature is the method's.
 */
interface Binding {
  readonly call: CallExpression;
  /** The signature whose parameter types the arguments meet. */
  readonly signature: Signature;
  /** The generic signature the call instantiates: the resolved one's, or the callee's own. */
  readonly declared: Signature | undefined;
  /** The parameter place each argument binds in `signature`. */
  readonly placed: () => readonly Placed[];
  /** The type arguments the call writes for the declared signature, if it writes them. */
  readonly written: readonly Node[] | undefined;
}

/** The signatures each call binds, each call read once. */
interface Bindings {
  of(call: CallExpression): readonly Binding[];
  /** Asks the checker for every call in batches; the bindings of each. */
  all(calls: readonly CallExpression[]): readonly Binding[];
}

/** One value read once, at its first use. */
function once<T>(read: () => T): () => T {
  let held: { readonly value: T } | undefined;
  return () => (held ??= { value: read() }).value;
}

/**
 * The signatures a project's calls bind, and the place each argument binds in each. A
 * direct call binds the signature the checker resolves, its places taking the types the
 * checker instantiates there. Through `call`, `apply` or `bind` a call binds every call
 * signature of the function, a place taking the type of the argument that fills it: the
 * checker instantiates those methods from the arguments, not from the function's own
 * parameters, so no instantiation of them says what the function keeps.
 */
function callBindings<Brand>(
  project: ProjectView<Brand>,
  invocation: (call: CallExpression) => Invocation,
): Bindings {
  const { queries } = project;
  const known = new Map<CallExpression, readonly Binding[]>();
  const passed = new Map<CallExpression, readonly (Type | undefined)[]>();
  const spanned = new Map<CallExpression, readonly Span[]>();
  const layouts = new Map<number, Layout>();
  const valueOf = (argument: Expression): Expression =>
    isSpreadElement(argument) ? argument.expression : argument;
  // An indirect call's places take its arguments' types, and a spread's type says how
  // many places it fills; a direct call with neither reads no argument's type.
  const typed = (call: CallExpression): boolean => {
    const invoked = invocation(call);
    return invoked.indirect || invoked.arguments.some(isSpreadElement);
  };
  const typesPassed = (call: CallExpression): readonly (Type | undefined)[] => {
    let types = passed.get(call);
    if (types === undefined) {
      types = typesAt(project, invocation(call).arguments.map(valueOf));
      passed.set(call, types);
    }
    return types;
  };
  const spans = (call: CallExpression): readonly Span[] => {
    let found = spanned.get(call);
    if (found === undefined) {
      const invoked = invocation(call);
      found = spansOf(
        project,
        invoked.arguments,
        invoked.listed,
        typed(call) ? typesPassed(call) : [],
      );
      spanned.set(call, found);
    }
    return found;
  };
  const layout = (signature: Signature): Layout => {
    let found = layouts.get(signature.id);
    if (found === undefined) {
      found = layoutOf(project, signature);
      layouts.set(signature.id, found);
    }
    return found;
  };
  const direct = (call: CallExpression, resolved: Signature | undefined): readonly Binding[] => {
    if (resolved === undefined) {
      return [];
    }
    const declared = queries.genericOf(resolved);
    const placed = once(() => placesIn(spans(call), layout(resolved)));
    return [{ call, signature: resolved, declared, placed, written: call.typeArguments }];
  };
  const indirect = (call: CallExpression, callee: Type | undefined): readonly Binding[] =>
    (callee === undefined ? [] : queries.signaturesOf(callee, SignatureKind.Call)).map(
      (signature) => {
        const placed = once(() => placesIn(spans(call), layout(signature)));
        return { call, signature, declared: signature, placed, written: undefined };
      },
    );
  const of = (call: CallExpression): readonly Binding[] => {
    let bound = known.get(call);
    if (bound === undefined) {
      const invoked = invocation(call);
      bound = invoked.indirect
        ? indirect(call, queries.typeAt(invoked.callee))
        : direct(call, queries.resolvedSignature(call));
      known.set(call, bound);
    }
    return bound;
  };
  const all = (calls: readonly CallExpression[]): readonly Binding[] => {
    const asked = calls.filter((call) => !known.has(call));
    const plain = asked.filter((call) => !invocation(call).indirect);
    queries.resolvedSignatures(plain).forEach((resolved, at) => {
      const call = plain[at];
      if (call !== undefined) {
        known.set(call, direct(call, resolved));
      }
    });
    const through = asked.filter((call) => invocation(call).indirect);
    const callees = typesAt(
      project,
      through.map((call) => invocation(call).callee),
    );
    const typing = asked.filter((call) => typed(call) && !passed.has(call));
    const values = typesAt(
      project,
      typing.flatMap((call) => invocation(call).arguments.map(valueOf)),
    );
    let offset = 0;
    for (const call of typing) {
      const count = invocation(call).arguments.length;
      passed.set(call, values.slice(offset, offset + count));
      offset += count;
    }
    through.forEach((call, at) => {
      known.set(call, indirect(call, callees[at]));
    });
    return calls.flatMap(of);
  };
  return { of, all };
}

/** One signature a call or a `new` expression binds its arguments to. */
type Bound = Pick<Binding, "signature" | "declared" | "placed">;

/** One argument of a call at the parameter it binds. */
export interface Argument {
  readonly value: Expression;
  readonly given: Type | undefined;
  /** The parameter's type as its function declares it, and as the call instantiates it. */
  readonly declared: Type | undefined;
  readonly instantiated: Type | undefined;
  readonly signature: Signature;
  readonly place: number;
}

/** The calls of one project, as the places their arguments go to. */
export interface Callees {
  /** The serializer one call hands its arguments to, as a record spells it. */
  serializer(node: CallExpression | NewExpression): string | undefined;
  /** Whether a call or a `new` expression runs code outside the analysis. */
  outside(node: CallExpression | NewExpression): boolean;
  /** Whether that code is a library's, not the language's own. */
  library(node: CallExpression | NewExpression): boolean;
  /** The function a call runs, as a record names it. */
  name(node: CallExpression | NewExpression): string;
  /** Each type parameter of the generic a call or a `new` expression runs, beside what it is given. */
  given(
    node: CallExpression | NewExpression,
  ): readonly (readonly [parameter: Type, argument: Type])[];
  /** The value a call through `call`, `apply` or `bind` gives the function as `this`. */
  receiver(call: CallExpression): Expression | undefined;
  /** Each value a call or a `new` expression hands on; none where the checker resolves no signature. */
  arguments(node: CallExpression | NewExpression): readonly Argument[] | undefined;
}

/**
 * The callees of one project's calls. A callee is outside the analysis where every
 * declaration the call resolves to is, or is ambient with no implementation in it.
 */
export function calleesOf<Brand>(
  input: DetectorInput<Brand>,
  chains: AliasChains,
  made: readonly NewExpression[],
): Callees {
  const { project, held, sites } = input;
  const { queries } = project;
  const own = project.ownPaths();
  const serializers = resolveEntries(project, held, [
    JSON_STRINGIFY,
    ...input.ts.serializers,
  ]).filter(namesADeclaration);
  const { of: invocation, callee: calleeOf } = sites.invocations;
  const nameOfId = new Map(held.symbols.map((symbol) => [symbol.id, symbol.name]));
  const inAnalysis = (path: string): boolean =>
    own.has(path) || input.consumers.some((root) => path === root || path.startsWith(`${root}/`));
  const implemented = implementedOwners(project, inAnalysis);
  const bindings = callBindings(project, invocation);
  // An ambient declaration has no body, so the code that runs is outside the analysis,
  // unless it is a member of an interface or an object type the analysis implements.
  const isOutside = (target: TSSymbol, declarations: readonly NodeHandle[]): boolean =>
    declarations.length > 0 &&
    declarations.every((handle) => {
      if (!inAnalysis(handle.path)) {
        return true;
      }
      const node = project.declarationAt(handle)?.node;
      if (node === undefined || (node.flags & NodeFlags.Ambient) === 0) {
        return false;
      }
      if (!(isInterfaceDeclaration(node.parent) || isTypeLiteralNode(node.parent))) {
        return true;
      }
      const owner = queries.parentOf(target);
      return owner === undefined || !implemented().has(owner.id);
    });
  // The declarations a call's resolved signature lies in, or all of them where it lies in
  // none: one merged into the callee's symbol says nothing of a call that resolves elsewhere.
  const calledDeclarations = (call: CallExpression, target: TSSymbol): readonly NodeHandle[] => {
    const all = canonicalDeclarations(target);
    const declaration = invocation(call).indirect
      ? undefined
      : bindings.of(call)[0]?.signature.declaration;
    const signature =
      declaration === undefined ? undefined : project.declarationAt(declaration)?.node;
    if (declaration === undefined || signature === undefined) {
      return all;
    }
    const containing = all.filter((handle) => {
      const node =
        handle.path === declaration.path ? project.declarationAt(handle)?.node : undefined;
      return node !== undefined && node.pos <= signature.pos && signature.end <= node.end;
    });
    return containing.length === 0 ? all : containing;
  };
  bindings.all(sites.calls.map((site) => site.call));
  const constructions = new Map<NewExpression, readonly Bound[]>();
  queries.resolvedSignatures(made).forEach((signature, at) => {
    const node = made[at];
    if (node !== undefined && signature !== undefined) {
      const args = node.arguments ?? [];
      const placed = (): readonly Placed[] =>
        placesIn(
          spansOf(
            project,
            args,
            false,
            args.some(isSpreadElement)
              ? typesAt(
                  project,
                  args.map((one) => (isSpreadElement(one) ? one.expression : one)),
                )
              : [],
          ),
          layoutOf(project, signature),
        );
      constructions.set(node, [{ signature, declared: queries.genericOf(signature), placed }]);
    }
  });
  const passedTo = (
    bound: readonly Bound[],
    passed: readonly Expression[],
  ): readonly Argument[] | undefined =>
    bound.length === 0
      ? undefined
      : bound.flatMap((one) => {
          const at = one.declared ?? one.signature;
          // A rest a type parameter types is that parameter's, whichever place an argument fills.
          const typed = (signature: Signature, placed: Placed): Type | undefined => {
            const rest =
              placed.rest || placed.place >= signature.parameters.length - 1
                ? queries.restTypeOf(signature)
                : undefined;
            return rest?.isTypeParameter() === true
              ? rest
              : placed.rest
                ? restElementOf(project, signature)
                : queries.parameterType(signature, placed.place);
          };
          return one.placed().flatMap((placed) => {
            const argument = passed[placed.argument];
            return argument === undefined
              ? []
              : [
                  {
                    value: isSpreadElement(argument) ? argument.expression : argument,
                    given: placed.given,
                    declared: placed.uncovered ? undefined : typed(at, placed),
                    instantiated: placed.uncovered ? undefined : typed(one.signature, placed),
                    signature: at,
                    place: placed.place,
                  },
                ];
          });
        });
  const outside = (node: CallExpression | NewExpression): boolean => {
    if (isCallExpression(node)) {
      const target = calleeOf(node);
      return target !== undefined && isOutside(target, calledDeclarations(node, target));
    }
    const name = nameOf(node.expression);
    let [symbol] = name === undefined ? [] : project.symbolsAt([project.handle(name)]);
    if (symbol !== undefined && (symbol.flags & SymbolFlags.Alias) !== 0) {
      symbol = queries.aliased(symbol);
    }
    return symbol !== undefined && isOutside(symbol, canonicalDeclarations(symbol));
  };
  return {
    serializer: (node) => {
      const target = isCallExpression(node) ? calleeOf(node) : undefined;
      const entry =
        target === undefined ? undefined : serializers.find((one) => names(one, target, chains));
      return entry === undefined ? undefined : spelledEntry(entry.entry, held);
    },
    outside,
    library: (node) => {
      const [one] = isCallExpression(node) ? bindings.of(node) : (constructions.get(node) ?? []);
      const path = one?.signature.declaration?.path;
      return (
        path !== undefined &&
        project.program.getSourceFileMetadata(path)?.isDefaultLibrary !== true &&
        outside(node)
      );
    },
    name: (node) => {
      const target = isCallExpression(node) ? calleeOf(node) : undefined;
      const [id] = target === undefined ? [] : chains.declarationsOf(target);
      return (
        nameOfId.get(id ?? "") ??
        (isCallExpression(node) ? invocation(node).callee : node.expression)
          .getText()
          .replace(/\s+/gu, "")
      );
    },
    given: (node) => {
      const [one] = isCallExpression(node) ? bindings.of(node) : (constructions.get(node) ?? []);
      const typed = one?.declared?.typeParameters ?? [];
      if (one?.declared === undefined || typed.length === 0) {
        return [];
      }
      const given = queries.argumentsOf(one.signature);
      return queries
        .signaturePartsOf(one.declared)
        .filter((part) => typed.includes(part.id))
        .flatMap((parameter, at) => {
          const argument = given[at];
          return argument === undefined ? [] : [[parameter, argument] as const];
        });
    },
    receiver: (call) => {
      const through = invocation(call);
      const callee = parenthesesRemoved(call.expression);
      return !through.indirect
        ? undefined
        : isCallExpression(callee)
          ? callee.arguments[0]
          : call.arguments[0];
    },
    arguments: (node) =>
      isCallExpression(node)
        ? passedTo(bindings.of(node), invocation(node).arguments)
        : passedTo(constructions.get(node) ?? [], node.arguments ?? []),
  };
}
