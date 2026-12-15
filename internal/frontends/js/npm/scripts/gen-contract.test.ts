import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { ROOT } from "../__test-helpers__/fixtures.ts";
import { GENERATED_CONFIG, generatedConfig } from "./gen-config.ts";
import { repositoryReader, GENERATED, generated } from "./gen-contract.ts";
import { GENERATED_REPORT, generatedReport } from "./gen-report.ts";

describe("the generated contract module", () => {
  it("is what the generator writes from the repository's Contract", async () => {
    expect(readFileSync(join(ROOT, GENERATED), "utf8")).toBe(await generated(repositoryReader));
  });

  it("moves when a planted kinds edit moves the copy it is written from", async () => {
    const planted = (path: string): string =>
      path === "contract/kinds.json"
        ? repositoryReader(path).replace('"name": "unused-member"', '"name": "planted-member"')
        : repositoryReader(path);

    const text = await generated(planted);

    expect(text).toContain('"planted-member"');
    expect(text).not.toBe(await generated(repositoryReader));
  });

  it("writes the report module the generator writes from the pinned schemas", async () => {
    expect(readFileSync(join(ROOT, GENERATED_REPORT), "utf8")).toBe(
      await generatedReport(repositoryReader),
    );
  });

  it("moves the report module when a planted schema edit moves the copy", async () => {
    const planted = (path: string): string =>
      path === "contract/report.schema.json"
        ? repositoryReader(path).replace(
            '"excluded_by_cgo": {',
            '"planted_member": { "type": "string" },\n    "excluded_by_cgo": {',
          )
        : repositoryReader(path);

    const text = await generatedReport(planted);

    expect(text).toContain("planted_member");
    expect(text).not.toBe(await generatedReport(repositoryReader));
  });

  it("writes the configuration module the generator writes from the pinned settings table", async () => {
    expect(readFileSync(join(ROOT, GENERATED_CONFIG), "utf8")).toBe(
      await generatedConfig(repositoryReader),
    );
  });

  it("keeps only the key and role of a row this analyzer's language does not read", async () => {
    const settings = JSON.parse(repositoryReader("contract/settings.json")) as {
      keys: { key: string; read_by: string[] }[];
    };
    for (const row of settings.keys) {
      if (row.key === "analysis.min_confidence") {
        row.read_by = row.read_by.filter((language) => language !== "ts");
      }
    }
    const planted = (path: string): string =>
      path === "contract/settings.json" ? JSON.stringify(settings) : repositoryReader(path);

    const text = await generatedConfig(planted);

    expect(text).toContain('{ key: "analysis.min_confidence", role: "setting", read: false }');
    expect(text).not.toContain("readonly min_confidence");
  });

  it("makes a setting this analyzer reads, with no default and not required, optional in both types", async () => {
    const settings = JSON.parse(repositoryReader("contract/settings.json")) as {
      keys: Record<string, unknown>[];
    };
    settings.keys.push({
      key: "reporters.planted_optional",
      role: "setting",
      read_by: ["ts"],
      value: { type: "string" },
    });
    const planted = (path: string): string =>
      path === "contract/settings.json" ? JSON.stringify(settings) : repositoryReader(path);

    const text = await generatedConfig(planted);
    const declared = (name: string): string =>
      text.slice(text.indexOf(`export interface ${name} {`)).split("\n}\n")[0] ?? "";

    expect(declared("ResolvedConfig")).toContain("readonly planted_optional?: string;");
    expect(declared("PartialConfig")).toContain("readonly planted_optional?: string;");
  });
});
