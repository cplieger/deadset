import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { treeFindings } from "../../__test-helpers__/tree-findings.ts";
import { detected, type Detected } from "../../__test-helpers__/detected.ts";
import { isolatedDocument } from "../../__test-helpers__/isolated.ts";

const TARGET = fixture("projects", "decorators");

/** The fixture swept for production, under its own configuration or the one given. */
function sweepFixture(document?: string): Detected {
  const path = join(TARGET, "deadset.json");
  return detected(TARGET, { document: isolatedDocument(document ?? readFileSync(path, "utf8")) });
}

/** The display name of one declaration of the run. */
function nameOf(swept: Detected, id: string): string {
  return swept.matrix.union.symbols.find((symbol) => symbol.id === id)?.name ?? id;
}

/** Each member the sweep reports dead, with the relation that found it. */
function deadMembers(swept: Detected): string[] {
  return swept.dead
    .map((candidate) => `${nameOf(swept, candidate.id)} ${candidate.relation}`)
    .filter((line) => line.includes("."));
}

describe("decorator", () => {
  const swept = sweepFixture();

  it("retains each decorated member and every member of a decorated class, at the decorator", () => {
    expect(
      swept.retained.map(
        (held) =>
          `${nameOf(swept, held.id)} ${held.site.path}:${String(held.site.line)}:${String(held.site.column)} ${held.detail}`,
      ),
    ).toEqual([
      "Handlers.onStart src/handlers.ts:7:3 decorated by @register",
      "Handlers.label src/handlers.ts:10:3 decorated by @field",
      "Widget.render src/handlers.ts:16:1 decorated by @component",
      "Widget.state src/handlers.ts:16:1 decorated by @component",
      "Widget.create src/handlers.ts:16:1 decorated by @component",
    ]);
  });

  it("reports an undecorated member, a private name of a decorated class and a member of a plain class", () => {
    expect(deadMembers(swept)).toEqual([
      "Handlers.undecorated reference-counting",
      "Widget.#hidden reference-counting",
      "Plain.run reference-counting",
    ]);
  });

  it("counts the decorator's own use as a reference to what it decorates, with the class switched off", () => {
    const unexempt = sweepFixture(
      JSON.stringify({
        target: { kind: "application" },
        exemptions: { disabled: ["decorator"] },
      }),
    );

    expect(deadMembers(unexempt)).toEqual([
      "Handlers.onStart reachability",
      "Handlers.label reachability",
      "Handlers.undecorated reference-counting",
      "Widget.render reference-counting",
      "Widget.state reference-counting",
      "Widget.#hidden reference-counting",
      "Widget.create reference-counting",
      "Plain.run reference-counting",
    ]);
  });
});

describe("a parameter property of a decorated class", () => {
  it("is judged by its reads, the decorator holding back the class's other members", () => {
    expect(
      treeFindings({
        "main.ts": [
          "function component(_value: unknown, _context: ClassDecoratorContext): void {}",
          "@component",
          "class View {",
          "  constructor(private readonly dialog: string, private readonly title: string) {}",
          "  shown(): string { return this.title; }",
          "}",
          'console.log(new View("d", "t").shown());',
          "",
        ].join("\n"),
      }).filter((one) => one.includes("View.")),
    ).toEqual(["DS1301 View.dialog"]);
  });
});
