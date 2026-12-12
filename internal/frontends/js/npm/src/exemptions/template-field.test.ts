import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { nodeHost } from "../node-host.ts";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { runSweep, type RunSweep } from "../analysis.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";
import { isolatedDocument } from "../../__test-helpers__/isolated.ts";

const TARGET = fixture("projects", "named-members");

/** The fixture swept for production under its own configuration, with the shipped detectors. */
function sweepFixture(): RunSweep {
  const document = join(TARGET, "deadset.json");
  const { config } = resolve({
    repository: { text: isolatedDocument(readFileSync(document, "utf8")), label: document },
  });
  const host = nodeHost();
  return runSweep(openEngine({ collectTiming: false }), host, scopeForDir(host, TARGET), config, {
    marked: [],
    mode: { production: true },
  });
}

/** One line per record of one class: the declaration's name, the site and the detail. */
function records(swept: RunSweep, exemptionClass: string): string[] {
  return swept.sweep.retained
    .filter((held) => held.class === exemptionClass)
    .map((held) => {
      const name = swept.matrix.union.symbols.find((symbol) => symbol.id === held.id)?.name;
      return `${name ?? held.id} ${held.site.path}:${String(held.site.line)}:${String(held.site.column)} ${held.detail}`;
    });
}

/** The display names of the members the sweep reports dead. */
function deadMembers(swept: RunSweep): string[] {
  return swept.sweep.candidates
    .map(
      (candidate) =>
        swept.matrix.union.symbols.find((symbol) => symbol.id === candidate.id)?.name ?? "",
    )
    .filter((name) => name.includes("."));
}

describe("template field", () => {
  const swept = sweepFixture();

  it("retains each member an action of a configured template names, at the configured delimiters", () => {
    expect(records(swept, "template-field")).toEqual([
      "Page.title templates/page.html:1:8 named by [[title]]",
      "Page.title templates/partial/footer.html:1:12 named by [[title | upper]]",
      "Page.body templates/page.html:2:12 named by [[page.body]]",
    ]);
  });

  it("holds back no private name, no static member, nothing a quoted string or an unclosed action names", () => {
    expect(deadMembers(swept)).toEqual([
      "Page.#secret",
      "Page.subtitle",
      "Page.draft",
      "Page.count",
      "Server.restart",
      "Server.#token",
    ]);
  });
});
