import { spawnSync } from "node:child_process";
import { cpSync, existsSync, readdirSync, rmSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { readReportOf } from "../../__test-helpers__/host.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";

/** The members of the programs that nothing runs, which are reported with certainty. */
const NEVER: Readonly<Record<string, readonly string[]>> = {
  "containers-plugins-and-hooks": ["ConsoleLogger01.flush"],
  "never-called": [
    "Conn08.ping",
    "Dot06.draw",
    "HttpError05.toResponse",
    "Req10.timeout",
    "Runner01.halt",
    "Runner02.halt",
    "Session09.touch",
    "Special07.parse",
    "User03.rename",
  ],
  "plain-javascript": ["Metrics01.teardown"],
  "stubs-guards-and-generics": ["Both07.[Symbol.asyncDispose]", "Fake01.spare", "Impl02.spare"],
  "texts-and-tables": ["C01.unused"],
};

/**
 * Each folder of `fixtures/shapes` is one program of small modules in which each method says
 * that it ran. Node.js runs the program, so what it says is the truth the analysis is held to.
 */
describe("the methods of a program", () => {
  it.each(readdirSync(fixture("shapes")))(
    "are judged as Node.js runs them: %s",
    (name) => {
      const entry = existsSync(fixture("shapes", name, "main.js")) ? "main.js" : "main.ts";
      const root = writeProject({
        "package.json": JSON.stringify({
          name: "@example/program",
          private: true,
          type: "module",
          main: `./${entry}`,
          dependencies: { legacy: "1.0.0" },
        }),
        "tsconfig.json": JSON.stringify({
          compilerOptions: {
            strict: true,
            target: "esnext",
            lib: ["esnext", "dom", "dom.iterable"],
            module: "nodenext",
            noEmit: true,
            allowImportingTsExtensions: true,
            allowJs: true,
          },
          include: ["**/*.ts", "**/*.js", "**/*.cjs"],
          exclude: ["modules"],
        }),
      });
      try {
        cpSync(fixture("shapes", name), root, { recursive: true });
        if (existsSync(join(root, "modules"))) {
          cpSync(join(root, "modules"), join(root, "node_modules"), { recursive: true });
          rmSync(join(root, "modules"), { recursive: true });
        }
        const { stdout, stderr } = spawnSync(process.execPath, [entry], {
          cwd: root,
          encoding: "utf8",
        });
        const ran = new Set(
          [...stdout.matchAll(/^RAN (.*)$/gmu)].flatMap(([, names]) => names?.split(",") ?? []),
        );
        expect(ran.size, stderr).toBeGreaterThan(0);
        const certain = readReportOf(root, {
          serialization: true,
          minConfidence: "possible",
          document: JSON.stringify({ target: { kind: "application" } }),
        })
          .findings.filter((finding) => finding.confidence === "certain")
          .map((finding) => finding.symbol.name);
        expect(certain.filter((method) => ran.has(method))).toEqual([]);
        expect(certain).toEqual(expect.arrayContaining([...(NEVER[name] ?? [])]));
      } finally {
        rmSync(root, { recursive: true, force: true });
      }
    },
    60_000,
  );
});
