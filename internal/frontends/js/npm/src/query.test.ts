import { rmSync } from "node:fs";
import { join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { SyntaxKind, type Expression, type Node } from "@typescript/native/ast";
import {
  SignatureKind,
  type APIRequestGenerator,
  type Checker,
  type Signature,
  type Symbol as TSSymbol,
  type Type,
} from "@typescript/native/sync";
import { nodeHost } from "./node-host.ts";
import { targetConfigFiles, writeProject } from "../__test-helpers__/projects.ts";
import { discoverProjects } from "./load/discover.ts";
import { FailureExit } from "./failure.ts";
import { propertyTables, queriesOf, type Batch, type Queries } from "./query.ts";
import { scopeForDir } from "./scope.ts";
import { openEngine, openSession } from "./session.ts";

/** The text the compiler server answers a question with when the question panicked. */
const PANIC = "panic: interface conversion: checker.TypeData is *checker.TypeReference";

/** The file of a fake program, whose every line holds ten characters. */
const FILE = {
  fileName: "/src/a.ts",
  text: "x".repeat(100),
  getLineAndCharacterOfPosition: (offset: number) => ({
    line: Math.floor(offset / 10),
    character: offset % 10,
  }),
};

/** One node of a fake program: its file and its offset are all the layer reads of it. */
function nodeAt(pos: number): Node {
  // A test fake: the layer reads only the file a node is in and its offset.
  return { pos, getSourceFile: () => FILE } as unknown as Node;
}

/** The failure one question ends the run with, as its class and its detail. */
function failureOf(ask: () => unknown): readonly [string, string] {
  try {
    ask();
  } catch (error: unknown) {
    if (error instanceof FailureExit) {
      return [error.failures[0].failureClass, error.failures[0].detail];
    }
    throw error;
  }
  throw new Error("the question was answered");
}

/** One symbol of a fake checker, named for the offset it answers for. */
function symbolFor(node: Node): TSSymbol {
  // A test fake: the answer is compared by identity of its name only.
  return { id: node.pos, name: `at${String(node.pos)}` } as unknown as TSSymbol;
}

/** One type of a fake checker, named for the offset it answers for. */
function typeFor(node: Node): Type {
  // A test fake: the answer is compared by its identity number only.
  return { id: node.pos } as unknown as Type;
}

/** A question that answers without a round trip, as a fake server answers it. */
function* answered<T>(answer: () => T): APIRequestGenerator<T> {
  yield* [];
  return answer();
}

/** A batch that runs each question to its end, the way the client's batch hands each its answer. */
const runEach: Batch = <T>(questions: readonly APIRequestGenerator<T>[]): T[] =>
  questions.map((question) => {
    let step = question.next();
    while (step.done !== true) {
      step = question.next();
    }
    return step.value;
  });

/**
 * A checker whose array lookup and contextual lookup panic wherever the run they are
 * asked over holds the node at `poisoned`, as the compiler server does on a type it
 * cannot convert.
 */
function panickingAt(poisoned: number): Checker {
  const panicsOn = (nodes: readonly Node[]): void => {
    if (nodes.some((node) => node.pos === poisoned)) {
      throw new Error(PANIC);
    }
  };
  const contextual = (node: Node): Type => {
    panicsOn([node]);
    return typeFor(node);
  };
  // A test fake: only the accessors the cases below ask are present.
  return {
    getSymbolAtLocation: (nodes: readonly Node[]) => {
      panicsOn(nodes);
      return nodes.map(symbolFor);
    },
    getContextualType: { gen: (node: Node) => answered(() => contextual(node)) },
  } as unknown as Checker;
}

const NODES = [nodeAt(10), nodeAt(20), nodeAt(30), nodeAt(40), nodeAt(50)];

describe("a question the server panics on", () => {
  const CONTEXT = NODES as unknown as readonly Expression[];

  it("ends the run, and its failure names the question, the place, the project and the panic", () => {
    // A test fake: the one accessor asked panics.
    const checker = {
      getTypeAtLocation: () => {
        throw new Error(`${PANIC}\n\ngoroutine 1 [running]`);
      },
    } as unknown as Checker;
    const queries = queriesOf(checker, "/src/tsconfig.json", runEach);

    expect(failureOf(() => queries.typeAt(nodeAt(25)))).toEqual([
      "unanswered-question",
      `the type checker failed on getTypeAtLocation for /src/a.ts:3 in the project /src/tsconfig.json (${PANIC}): leave the file out of the compiler configuration, or name the other languages alone with --languages, and report this line to the maintainers of deadset-ts`,
    ]);
  });

  it.each([
    ["an array question", (queries: Queries) => queries.symbolsAt(NODES)],
    ["a batch of questions", (queries: Queries) => queries.contextualTypes(CONTEXT)],
  ])("is found among the others of %s", (_name, ask) => {
    const queries = queriesOf(panickingAt(30), "/src/tsconfig.json", runEach);

    expect(failureOf(() => ask(queries))[1]).toContain(" for /src/a.ts:4 in the project ");
  });

  it("ends no run where only the batch panics and each part of it is answered", () => {
    const runs: number[] = [];
    const failing: Batch = (questions) => {
      runs.push(questions.length);
      if (questions.length > 1) {
        throw new Error(PANIC);
      }
      return runEach(questions);
    };
    const queries = queriesOf(panickingAt(-1), "/src/tsconfig.json", failing);

    const answers = queries.contextualTypes(CONTEXT.slice(0, 3));

    expect(answers.map((answer) => answer?.id)).toEqual([10, 20, 30]);
    expect(runs).toEqual([3, 2, 1, 1, 1]);
  });

  it("answers no signature for a type the checker made up alone", () => {
    // A test fake: the server panics on every type's signatures.
    const checker = {
      getSignaturesOfType: () => {
        throw new Error(PANIC);
      },
    } as unknown as Checker;
    const queries = queriesOf(checker, "/src/tsconfig.json", runEach);
    const type = (object: boolean, symbol?: object): Type =>
      ({ id: 1, isObjectType: () => object, getSymbol: () => symbol }) as unknown as Type;

    expect(queries.signaturesOf(type(true), SignatureKind.Call)).toEqual([]);
    for (const written of [type(false), type(true, { name: "__type", declarations: [] })]) {
      expect(failureOf(() => queries.signaturesOf(written, SignatureKind.Call))[0]).toBe(
        "unanswered-question",
      );
    }
  });

  it("is named by the last node asked about where a type or a signature has no place", () => {
    const panics = (): never => {
      throw new Error(PANIC);
    };
    // A test fake: every accessor but the first panics.
    const checker = {
      getTypeAtLocation: () => undefined,
      getSymbolAtLocation: (nodes: readonly Node[]) => nodes.map(symbolFor),
      getPropertiesOfType: panics,
      getReturnTypeOfSignature: panics,
      getAliasedSymbol: panics,
      resolveName: panics,
    } as unknown as Checker;
    const queries = queriesOf(checker, "/src/tsconfig.json", runEach);
    const place = (ask: () => unknown): string =>
      / for (.*) in the project /u.exec(failureOf(ask)[1])?.[1] ?? "";
    const type = { id: 1 } as unknown as Type;

    expect(place(() => queries.propertiesOf(type))).toBe("a type");
    expect(failureOf(() => queries.propertiesOf(type))[1]).not.toContain("leave the file out");
    queries.typeAt(nodeAt(40));
    expect(place(() => queries.propertiesOf(type))).toBe("a type met after /src/a.ts:5");
    const declared = {
      id: 3,
      getSymbol: () => ({ name: "State", declarations: [{ path: "/src/b.ts" }] }),
    } as unknown as Type;
    expect(place(() => queries.propertiesOf(declared))).toBe(
      "the type State of /src/b.ts met after /src/a.ts:5",
    );
    expect(place(() => queries.returnTypeOf({ id: 2 } as unknown as Signature))).toBe(
      "a signature met after /src/a.ts:5",
    );
    expect(place(() => queries.resolveName("n", 0, undefined, false))).toBe(
      "the name n met after /src/a.ts:5",
    );
    const symbol = { name: "lost", declarations: [{ path: "/src/b.ts" }] } as unknown as TSSymbol;
    expect(place(() => queries.aliased(symbol))).toBe("the symbol lost of /src/b.ts");
    queries.symbolsAt(NODES);
    expect(place(() => queries.propertiesOf(type))).toBe("a type met after /src/a.ts:6");
  });

  it.each([
    ["the file that fails alone", [false, true], "/src/two.ts:1"],
    ["the whole program where each file is answered alone", [false, false], "the whole program"],
  ])("about every file at once is named by %s", (_name, fails, place) => {
    const files = ["/src/one.ts", "/src/two.ts"].map(
      (fileName) =>
        // A test fake: the layer reads a file's name and where its first line begins.
        ({ ...FILE, fileName, pos: 0, getSourceFile: () => ({ ...FILE, fileName }) }) as never,
    );
    const queries = queriesOf({} as Checker, "/src/tsconfig.json", runEach);

    const failure = failureOf(() =>
      queries.overFiles("getSemanticDiagnostics", files, (file) => {
        if (file === undefined || fails[files.indexOf(file as never)] === true) {
          throw new Error(PANIC);
        }
      }),
    );

    expect(failure).toEqual([
      "unanswered-question",
      expect.stringContaining(` failed on getSemanticDiagnostics for ${place} in the project `),
    ]);
  });
});

describe("a server that breaks its protocol", () => {
  it("ends the run where it answers fewer questions than it was asked", () => {
    // A test fake: the array lookup drops its last answer.
    const checker = {
      getSymbolAtLocation: (nodes: readonly Node[]) => nodes.slice(1).map(symbolFor),
    } as unknown as Checker;
    const queries = queriesOf(checker, "/src/tsconfig.json", runEach);

    const [failureClass, detail] = failureOf(() => queries.symbolsAt(NODES));

    expect(failureClass).toBe("product-fault");
    expect(detail).toContain("got 4 answers to 5 questions of getSymbolAtLocation");
  });

  it.each([
    ["an array question", (queries: Queries) => queries.symbolsAt(NODES)],
    ["a single question", (queries: Queries) => queries.typeAt(nodeAt(10))],
    ["a batch", (queries: Queries) => queries.contextualTypes(NODES as unknown as Expression[])],
  ])("ends the run with its own error where the channel closes on %s", (_name, ask) => {
    const closes = (): never => {
      throw new Error("the compiler server closed its channel");
    };
    // A test fake: every accessor asked fails as a closed channel does.
    const checker = {
      getSymbolAtLocation: closes,
      getTypeAtLocation: closes,
      getContextualType: { gen: closes },
    } as unknown as Checker;

    expect(() => ask(queriesOf(checker, "/src/tsconfig.json", runEach))).toThrow(
      /^the compiler server closed its channel$/u,
    );
  });
});

describe("questions over many locations", () => {
  it("go out as one round trip per capped run of a batch, each answered once and in order", () => {
    const runs: number[] = [];
    const counting: Batch = (questions) => {
      runs.push(questions.length);
      return runEach(questions);
    };
    const queries = queriesOf(panickingAt(-1), "/src/tsconfig.json", counting);
    const ids = (nodes: readonly Node[], cap: number): unknown[] =>
      queries
        .contextualTypes(nodes as unknown as readonly Expression[], cap)
        .map((answer) => answer?.id);

    expect(ids(NODES, 2)).toEqual([10, 20, 30, 40, 50]);
    expect(ids(NODES.slice(0, 4), 2)).toEqual([10, 20, 30, 40]);
    expect(ids([], 2)).toEqual([]);
    expect(runs).toEqual([2, 2, 1, 2, 2]);
  });

  it("go out as one array question per capped run, each answered once and in order", () => {
    const runs: number[][] = [];
    // A test fake: only the array lookup is asked.
    const checker = {
      getSymbolAtLocation: (nodes: readonly Node[]) => {
        runs.push(nodes.map((node) => node.pos));
        return nodes.map(symbolFor);
      },
    } as unknown as Checker;
    const queries = queriesOf(checker, "/src/tsconfig.json", runEach);

    const answers = queries.symbolsAt(NODES, 2);

    expect(answers.map((answer) => answer?.name)).toEqual(["at10", "at20", "at30", "at40", "at50"]);
    expect(runs).toEqual([[10, 20], [30, 40], [50]]);
  });

  it("put each run through the run's ask, naming the place of each of its questions", () => {
    const asked: string[] = [];
    const queries = queriesOf(
      panickingAt(-1),
      "/src/tsconfig.json",
      runEach,
      (accessor, locations, question) => {
        asked.push(`${accessor} ${locations().join(" ")}`);
        return question();
      },
    );

    queries.contextualTypes(NODES.slice(0, 2) as unknown as readonly Expression[]);

    expect(asked).toEqual(["getContextualType /src/a.ts:2 /src/a.ts:3"]);
  });
});

describe("the questions a fake checker answers", () => {
  it("resolve an identifier by name, and ask nothing of another node", () => {
    const resolved: number[] = [];
    // A test fake: only the name lookup is asked.
    const checker = {
      getResolvedSymbol: (node: Node) => {
        resolved.push(node.pos);
        return symbolFor(node);
      },
    } as unknown as Checker;
    const queries = queriesOf(checker, "/src/tsconfig.json", runEach);
    // A test fake: the layer reads a node's kind, file and offset.
    const identifier = { ...nodeAt(10), kind: SyntaxKind.Identifier } as unknown as Node;
    const call = { ...nodeAt(20), kind: SyntaxKind.CallExpression } as unknown as Node;

    const answers = [queries.resolvedSymbol(identifier), queries.resolvedSymbol(call)];

    expect(answers.map((answer) => (typeof answer === "object" ? answer.name : answer))).toEqual([
      "at10",
      undefined,
    ]);
    expect(resolved).toEqual([10]);
  });

  it("answer a type that is no union or intersection as its own one constituent", () => {
    const queries = queriesOf({} as Checker, "/src/tsconfig.json", runEach);
    // A test fake: the layer reads only what kind of type it is and its constituents.
    const plain = { id: 1, isUnionType: () => false, isIntersectionType: () => false };
    const parts = [{ id: 2 }, { id: 3 }];
    const union = { id: 4, isUnionType: () => true, getTypes: () => parts };

    expect(queries.constituents(plain as unknown as Type)).toEqual([plain]);
    expect(queries.constituents(union as unknown as Type)).toEqual(parts);
  });

  it("answer no generic signature for a signature that instantiates none, asking nothing", () => {
    const queries = queriesOf({} as Checker, "/src/tsconfig.json", runEach);
    const generic = { id: 1 };
    // A test fake: the layer reads a signature's target and asks for it.
    const instantiated = { id: 2, target: generic, getTarget: () => generic };
    const plain = {
      id: 3,
      target: undefined,
      getTarget: () => {
        throw new Error("asked for the target of a signature without one");
      },
    };

    expect(queries.genericOf(instantiated as unknown as Signature)).toBe(generic);
    expect(queries.genericOf(plain as unknown as Signature)).toBeUndefined();
  });
});

describe("the property tables", () => {
  it("ask for one type's properties once", () => {
    const asked: number[] = [];
    // A test fake: a type is read by its identity number only.
    const type = (id: number): Type => ({ id }) as unknown as Type;
    const property = { name: "p" } as unknown as TSSymbol;
    const tables = propertyTables({
      propertiesOf: (one) => {
        asked.push(one.id);
        return one.id === 2 ? [] : [property];
      },
    });

    const reads = [1, 1, 2, 2].map((id) => tables.of(type(id)));

    expect(reads).toEqual([
      { properties: [property], asked: true },
      { properties: [property], asked: false },
      { properties: [], asked: true },
      { properties: [], asked: false },
    ]);
    expect(asked).toEqual([1, 2]);
  });
});

const roots: string[] = [];
afterAll(() => {
  for (const root of roots) {
    rmSync(root, { recursive: true, force: true });
  }
});

describe("a question the compiler server itself panics on", () => {
  it("ends the run, and the session answers the next question", () => {
    const root = writeProject({ "src/a.ts": "export const value: string = 'x';\n" });
    roots.push(root);
    const host = nodeHost();
    const engine = openEngine({ collectTiming: false });
    const configFiles = targetConfigFiles(discoverProjects(engine, host, scopeForDir(host, root)));

    const answers = openSession(engine, configFiles, {}, (opened) =>
      opened.views.map((project) => {
        const file = project.ownSourceFiles().find((one) => one.fileName.endsWith("a.ts"));
        const module =
          file === undefined ? undefined : project.symbolsAt([project.handle(file)])[0];
        const value =
          module === undefined ? undefined : project.queries.exportsOf(module).get("value");
        if (value === undefined) {
          throw new Error("the module exports value");
        }
        // The server asserts that the symbol it is asked to step along is an alias.
        const failure = failureOf(() => project.queries.immediateAliased(value));
        const type = project.queries.typeOfSymbol(value);
        return [failure, type === undefined ? "none" : project.queries.typeToString(type)];
      }),
    );

    expect(answers).toEqual([
      [
        [
          "unanswered-question",
          expect.stringContaining(
            `failed on getImmediateAliasedSymbol for the symbol value of ${join(root, "src/a.ts")} in the project ${join(root, "tsconfig.json")} (panic: `,
          ),
        ],
        "string",
      ],
    ]);
  });
});
