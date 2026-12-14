import { EXEMPTION_CLASSES } from "../contract/contract.generated.ts";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, expectTypeOf, it } from "vitest";
import { contractDocument, fixture } from "../../__test-helpers__/fixtures.ts";
import { detected, type Detected } from "../../__test-helpers__/detected.ts";
import { TS_EXEMPTION_CLASSES, type ExemptionClass, type TSExemptionClass } from "./classes.ts";
import {
  detect,
  exemptionsOf,
  settle,
  type Detector,
  type DetectorInput,
  type Detectors,
  type Evidence,
} from "./lifecycle.ts";
import { positionKey } from "../position.ts";
import type { Inventory, InventorySymbol } from "../inventory.ts";
import type { Position } from "../position.ts";
import type { Reference } from "../references.ts";
import { Unanswerable } from "../query.ts";
import { resolve } from "../resolve.ts";
import type { Exemption } from "./lifecycle.ts";
import type { Mode } from "../tests/file-class.ts";

const PRODUCTION: Mode = { production: true };
const PLAIN: Mode = { production: false };
const SITE: Position = { path: "src/a.ts", line: 1, column: 1 };

/** The records one project's detectors found, with no class switched off. */
function recordsOf<Brand>(
  input: Omit<DetectorInput<Brand>, "sites">,
  detectors: Detectors,
): readonly Exemption[] {
  return exemptionsOf(detect(input, detectors, new Set()));
}

describe("the class registry", () => {
  const contract = contractDocument("exemptions.json")["exemptions"] as {
    class: string;
    languages: string[];
    confidence: string;
    typescript_visibility?: { private: boolean; private_name: boolean };
  }[];

  it("runs on TypeScript exactly the classes the vocabulary lists for it", () => {
    expect(TS_EXEMPTION_CLASSES).toEqual(
      contract.filter((row) => row.languages.includes("ts")).map((row) => row.class),
    );
  });

  it("holds no class it does not list, so a record of one does not compile", () => {
    expectTypeOf<TSExemptionClass>().toEqualTypeOf<
      | "interface-satisfaction"
      | "enum-group"
      | "generated-file"
      | "template-field"
      | "reflective-lookup"
      | "decorator"
      | "injection-container"
      | "framework-lifecycle"
      | "serialization-contract"
    >();
    // @ts-expect-error a class the vocabulary does not hold
    const unknown: TSExemptionClass = "unknown-class";
    // @ts-expect-error a class that runs on Go only
    const goOnly: TSExemptionClass = "encoding-reflection";

    const names = EXEMPTION_CLASSES.map((row) => row.class);

    expect(names, "a name outside the vocabulary").not.toContain(unknown);
    expect(names, "a class of the vocabulary another language runs").toContain(goOnly);
  });
});

describe("the per-class disable switch", () => {
  const configured = (disabled: readonly ExemptionClass[]) =>
    resolve({
      repository: {
        text: JSON.stringify({ target: { kind: "application" }, exemptions: { disabled } }),
        label: "deadset.json",
      },
    }).config;

  it("switches off the classes it names, a class another language runs included", () => {
    const config = configured(["decorator", "encoding-reflection"]);
    const found: Detector = () => [{ id: "a", detail: "named by @register", site: SITE }];
    const input = { held: { symbols: [] } } as unknown as Omit<DetectorInput<never>, "sites">;

    expect(config.exemptions.disabled).toEqual(["decorator", "encoding-reflection"]);
    expect(
      detect(input, new Map([["decorator", found]]), new Set(config.exemptions.disabled)),
    ).toEqual([]);
    expect(
      detect(input, new Map([["enum-group", found]]), new Set(config.exemptions.disabled)),
    ).toHaveLength(1);
  });
});

/** One record of a class at one site of `src/a.ts`. */
function record(
  id: string,
  exemptionClass: TSExemptionClass,
  detail: string,
  line: number,
  path = "src/a.ts",
): Exemption {
  return { id, class: exemptionClass, detail, site: { path, line, column: 1 } };
}

describe("a detector the checker leaves without an answer", () => {
  /** One declaration of the given kind at its own line of `src/a.ts`. */
  const ofKind = (name: string, kind: InventorySymbol["kind"], line: number): InventorySymbol => ({
    id: `src/a.ts:${String(line)}:1`,
    ref: `ts://@example/memory/src/a.ts#${name}`,
    name,
    kind,
    position: { path: "src/a.ts", line, column: 1 },
    endLine: line,
    parent: "src/a.ts:1:1",
    exported: false,
    visibility: "public",
    static: false,
  });

  it("holds back every declaration of the project its class could hold back", () => {
    const symbols = [
      ofKind("run", "function", 2),
      ofKind("Shape.area", "method", 3),
      ofKind("Shape.label", "class-member", 4),
      ofKind("Color.Red", "enum-member", 5),
    ];
    const stopped: Detector = () => {
      throw new Unanswerable();
    };
    // A test fake: the detector stops before it reads the project, so only the
    // declarations are read.
    const input = { held: { symbols } } as unknown as Omit<DetectorInput<never>, "sites">;

    const held = recordsOf(input, new Map([["interface-satisfaction", stopped]]));

    expect(
      held.map((one) => `${one.id} ${one.class} ${one.detail} ${String(one.unanswered)}`),
    ).toEqual([
      "src/a.ts:3:1 interface-satisfaction kept live by a question the checker did not answer true",
      "src/a.ts:4:1 interface-satisfaction kept live by a question the checker did not answer true",
    ]);
  });

  it("holds back every declaration but a file where its class names no kinds", () => {
    const symbols = [
      ofKind("src/a.ts", "file", 1),
      ofKind("run", "function", 2),
      ofKind("Shape.area", "method", 3),
    ];
    const stopped: Detector = () => {
      throw new Unanswerable();
    };
    const input = { held: { symbols } } as unknown as Omit<DetectorInput<never>, "sites">;

    const held = recordsOf(input, new Map([["decorator", stopped]]));

    expect(held.map((one) => one.id)).toEqual(["src/a.ts:2:1", "src/a.ts:3:1"]);
  });

  it("lets any other failure end the run", () => {
    const broken: Detector = () => {
      throw new Error("the compiler server closed its channel");
    };
    const input = { held: { symbols: [] } } as unknown as Omit<DetectorInput<never>, "sites">;

    expect(() => recordsOf(input, new Map([["enum-group", broken]]))).toThrow("closed its channel");
  });
});

describe("the records a run holds", () => {
  it("keeps one record per declaration, class and detail, the one at the first site", () => {
    const later = record("src/a.ts:2:1", "decorator", "named by @register", 9);
    const earlier = record("src/a.ts:2:1", "decorator", "named by @register", 3, "src/0.ts");

    expect(exemptionsOf([later, earlier])).toEqual([earlier]);
  });

  it("keeps a second detail and a second class of one declaration as records of their own", () => {
    const named = record("src/a.ts:2:1", "decorator", "named by @register", 5);
    const passed = record("src/a.ts:2:1", "serialization-contract", "passed to JSON.stringify", 5);
    const other = record("src/a.ts:2:1", "decorator", "named by @inject", 4);

    expect(exemptionsOf([passed, named, other])).toEqual([other, named, passed]);
  });

  it("orders the records of one site and class by their declaration", () => {
    const records = ["src/a.ts:9:1", "src/a.ts:2:1", "src/a.ts:5:1"].map((id) =>
      record(id, "decorator", "named by @register", 3),
    );

    expect(exemptionsOf(records).map((one) => one.id)).toEqual([
      "src/a.ts:2:1",
      "src/a.ts:5:1",
      "src/a.ts:9:1",
    ]);
  });
});

/** The record one class keeps of one in-memory declaration, at the declaration. */
function exemptionOf(symbol: InventorySymbol): Exemption {
  return { id: symbol.id, class: "decorator", detail: "named by @register", site: symbol.position };
}

describe("the records the run settles", () => {
  const source = file();
  const method = { ...declared("Shape.area", 3), kind: "interface-method" as const };
  const member = declared("Square.area", 4);
  const kept = declared("kept", 5);
  const written = declared("written", 6);
  const tested = declared("tested", 7);
  const held = { symbols: [source, method, member, kept, written, tested] } as unknown as Inventory;
  const records: Exemption[] = [
    {
      ...exemptionOf(member),
      class: "interface-satisfaction",
      implementing: { methods: [method.id], empty: false },
    },
    exemptionOf(kept),
    { ...exemptionOf(written), whileWritten: true },
    { ...exemptionOf(tested), site: { path: "src/a.test.ts", line: 2, column: 1 } },
  ];
  const testSource = file("src/a.test.ts");
  const run = (mode: Mode, written: readonly string[], calls: readonly Reference[] = []) =>
    settle(
      [
        {
          records,
          held: { symbols: [...held.symbols, testSource] } as unknown as Inventory,
          testFiles: new Set(["src/a.test.ts"]),
        },
      ],
      { references: calls, written: new Set(written), mode },
    );

  it("drops what implements only uncalled methods, waits for a write, and turns test-file evidence into a test reference", () => {
    const [only] = run(PRODUCTION, []);

    expect(only?.records.map((one) => one.id)).toEqual([kept.id]);
    expect(only?.references.map((one) => `${one.from} ${one.to} ${String(one.test)}`)).toEqual([
      `${method.id} ${member.id} false`,
      `${testSource.id} ${tested.id} true`,
    ]);
  });

  it("keeps what a called method, a counted write and a mode with no production split hold", () => {
    const [only] = run(PLAIN, [written.id], [reference(kept, method)]);

    expect(only?.records.map((one) => one.id).sort()).toEqual(
      [member.id, kept.id, written.id, tested.id].sort(),
    );
    expect(only?.references).toEqual([]);
  });
});

/** One declaration of an in-memory graph, a function at its own line of one file. */
function declared(name: string, line: number, path = "src/a.ts"): InventorySymbol {
  return {
    id: `${path}:${String(line)}:1`,
    ref: `ts://@example/memory/${path}#${name}`,
    name,
    kind: "function",
    position: { path, line, column: 1 },
    endLine: line,
    parent: `${path}:1:1`,
    exported: false,
    visibility: "public",
    static: false,
  };
}

/** The file node one in-memory declaration belongs to. */
function file(path = "src/a.ts"): InventorySymbol {
  return { ...declared(path, 1, path), ref: `ts://@example/memory/${path}#`, kind: "file" };
}

/** One reference between two in-memory declarations. */
function reference(from: InventorySymbol, to: InventorySymbol, test = false): Reference {
  return {
    from: from.id,
    to: to.id,
    position: from.position,
    use: "read",
    resolution: "batch",
    test,
  };
}

const TARGET = fixture("projects", "exemptions");
const HELD = "src/held.ts";
const TEST = "src/held.test.ts";

/** The fixture's declaration one file and display name spell. */
function at(held: Inventory, path: string, name: string): InventorySymbol {
  const found = held.symbols.find(
    (symbol) => symbol.position.path === path && symbol.name === name,
  );
  if (found === undefined) {
    throw new Error(`the fixture declares no ${name} in ${path}`);
  }
  return found;
}

function evidence(
  held: Inventory,
  path: string,
  name: string,
  detail: string,
  site?: Position,
): Evidence {
  const symbol = at(held, path, name);
  return { id: symbol.id, detail, site: site ?? symbol.position };
}

/**
 * A detector for each of four classes, standing for the real ones: each names the
 * fixture's declarations by name and records the evidence at a declaration's site.
 */
const DETECTORS: Detectors = new Map<TSExemptionClass, Detector>([
  [
    "decorator",
    ({ held }) => [
      evidence(held, HELD, "heldTwice", "named by @register"),
      evidence(held, HELD, "liveAnyway", "named by @register"),
    ],
  ],
  [
    "serialization-contract",
    ({ held }) => [
      evidence(
        held,
        HELD,
        "heldTwice",
        "passed to JSON.stringify",
        at(held, HELD, "keptByHeld").position,
      ),
      evidence(held, HELD, "heldTwice", "passed to JSON.stringify"),
    ],
  ],
  [
    "framework-lifecycle",
    ({ held }) => [evidence(held, TEST, "heldInATest", "named by the runner")],
  ],
  [
    "reflective-lookup",
    ({ held }) => [evidence(held, HELD, "heldByDisabled", "looked up by Reflect.get")],
  ],
]);

/** One fixture, swept under its own configuration with one detector table. */
/** The `print-retained` listing of one sweep: per held-back declaration, its records. */
function retainedLines(swept: Detected): readonly string[] {
  return swept.matrix.union.symbols.flatMap((symbol) => {
    const records = swept.retained.filter((record) => record.id === symbol.id);
    return records.length === 0
      ? []
      : [
          [
            symbol.ref,
            positionKey(symbol.position),
            ...records.flatMap((record) => [record.class, positionKey(record.site), record.detail]),
          ].join("\t"),
        ];
  });
}

function sweepFixture(mode: Mode, target = TARGET, detectors = DETECTORS): Detected {
  const document = join(target, "deadset.json");
  return detected(target, { document: readFileSync(document, "utf8"), mode, detectors });
}

/** The display name of one declaration of the run. */
function nameOfId(run: Detected, id: string): string {
  return run.matrix.union.symbols.find((symbol) => symbol.id === id)?.name ?? id;
}

/** The display names of the candidates of one run's sweep. */
function deadNames(run: Detected): string[] {
  return run.dead.map(
    (candidate) =>
      run.matrix.union.symbols.find((symbol) => symbol.id === candidate.id)?.name ?? "",
  );
}

/** The display name and class of each retained record of one run. */
function retainedNames(run: Detected): string[] {
  return run.retained.map(
    (held) =>
      `${run.matrix.union.symbols.find((symbol) => symbol.id === held.id)?.name ?? ""} ${held.class}`,
  );
}

describe("the framework over a project", () => {
  it("lists every held-back declaration with its classes, and not the declaration a reference holds live", async () => {
    const production = sweepFixture(PRODUCTION);

    expect(retainedNames(production)).toEqual([
      "heldTwice decorator",
      "heldTwice serialization-contract",
    ]);
    await expect(
      `${retainedLines(production).join("\n")}\n`,
      "regenerate with `npx vitest --run -u src/exemptions/lifecycle.test.ts` and review the diff",
    ).toMatchFileSnapshot(fixture("golden", "exemptions.retained.txt"));
  });

  it("reports no candidate an exemption holds back, so no finding is built with a retained_by", () => {
    const production = sweepFixture(PRODUCTION);
    const retainedBy = (id: string): string[] =>
      production.retained.filter((held) => held.id === id).map((held) => held.class);

    expect(production.retained.length, "the run holds something back").toBeGreaterThan(0);
    expect(production.dead.flatMap((candidate) => retainedBy(candidate.id))).toEqual([]);
  });

  it("holds live what a held-back declaration references, and lists it nowhere", () => {
    const production = sweepFixture(PRODUCTION);

    expect(deadNames(production)).not.toContain("keptByHeld");
    expect(retainedNames(production).some((name) => name.startsWith("keptByHeld"))).toBe(false);
  });

  it("drops the records of a class the configuration switches off", () => {
    expect(deadNames(sweepFixture(PRODUCTION)), "production").toContain("heldByDisabled");
    expect(deadNames(sweepFixture(PLAIN)), "plain").toContain("heldByDisabled");
  });

  it("holds evidence written in a test file under the plain mode alone", () => {
    const production = sweepFixture(PRODUCTION);
    const plain = sweepFixture(PLAIN);
    const classes = (run: Detected): string[] =>
      run.exempt
        .filter((record) => record.site.path === TEST)
        .map((record) => `${nameOfId(run, record.id)} ${record.class}`);

    // The report says nothing of test code in either mode, so the record is read directly.
    expect(deadNames(production), "production").toEqual(["heldByDisabled"]);
    expect(deadNames(plain), "plain").toEqual(["heldByDisabled"]);
    expect(classes(production), "production").toEqual([]);
    expect(classes(plain), "plain").toEqual(["heldInATest framework-lifecycle"]);
  });

  it("counts evidence written in a test file as a test reference under a production mode", () => {
    const production = sweepFixture(PRODUCTION);
    const heldInATest = production.matrix.union.symbols.find(
      (symbol) => symbol.name === "heldInATest",
    );

    expect(
      production.matrix.union.references
        .filter((reference) => reference.to === heldInATest?.id)
        .map((reference) => `${reference.position.path} ${String(reference.test)}`),
    ).toEqual(["src/held.test.ts true"]);
  });

  it("holds by the gap nothing a detector found evidence for", () => {
    expect(sweepFixture(PRODUCTION).held).toEqual([]);
  });

  it("holds by the gap every production declaration a detector that could not finish holds back", () => {
    const stopped: Detectors = new Map<TSExemptionClass, Detector>([
      [
        "decorator",
        () => {
          throw new Unanswerable();
        },
      ],
    ]);
    const swept = sweepFixture(PRODUCTION, TARGET, stopped);
    const nameOf = (id: string): string =>
      swept.matrix.union.symbols.find((symbol) => symbol.id === id)?.name ?? id;

    expect(swept.held.map(nameOf)).toEqual([
      "heldTwice",
      "keptByHeld",
      "liveAnyway",
      "heldByDisabled",
    ]);
  });
});

describe("the private members a class may retain", () => {
  const visibility = fixture("projects", "member-visibility");
  const MEMBERS = "src/held.ts";
  const allThree = (detail: string): Detector => {
    const named = (held: Inventory, name: string): Evidence =>
      evidence(held, MEMBERS, name, detail);
    return ({ held }) => [
      named(held, "Held.visible"),
      named(held, "Held.hidden"),
      named(held, "Held.#named"),
    ];
  };
  const swept = (): Detected =>
    sweepFixture(
      PRODUCTION,
      visibility,
      new Map<TSExemptionClass, Detector>([
        ["interface-satisfaction", allThree("satisfies Shape")],
        ["decorator", allThree("named by @register")],
      ]),
    );

  it("drops evidence on a private member under a class that retains neither kind, and on a private name under every class", () => {
    const run = swept();

    expect(retainedNames(run)).toEqual([
      "Held.visible decorator",
      "Held.visible interface-satisfaction",
      "Held.hidden decorator",
    ]);
    expect(deadNames(run)).toEqual(["Held.#named"]);
  });
});

describe("the framework over the projects of a run", () => {
  it("holds a record one project found in every project, and retains it once", () => {
    const shared = "src/shared.ts";
    const appOnly: Detectors = new Map<TSExemptionClass, Detector>([
      [
        "decorator",
        ({ project, held }) =>
          project.configFile.endsWith("/tsconfig.json")
            ? [evidence(held, shared, "deadCaller", "named by @register")]
            : [],
      ],
    ]);
    const swept = sweepFixture(PLAIN, fixture("projects", "two-configurations"), appOnly);

    expect(swept.matrix.configurations, "the scripts project is swept first").toEqual([
      "scripts",
      "app",
    ]);
    expect(deadNames(swept)).toEqual(["appOnlyDead", "deadEverywhere"]);
    expect(retainedNames(swept)).toEqual(["deadCaller decorator"]);
  });
});
