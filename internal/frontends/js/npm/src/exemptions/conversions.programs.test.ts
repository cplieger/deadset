import { spawnSync } from "node:child_process";
import { cpSync, existsSync, readdirSync, rmSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { fatesIn } from "../../__test-helpers__/conversions.ts";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";

/** The programs that need a framework to run, by what is known of their conversion methods. */
const READ_ALONE: Readonly<Record<string, Readonly<Record<string, string>>>> = {
  "decorated-by-a-framework": { "Money.toJSON": "possible" },
};

/** A class whose values no line of its program converts. */
const NEVER = /^K\d+\./u;

/**
 * Each folder of `fixtures/conversions` is one program of many small modules, and each of
 * its classes says that it was converted. Node.js runs the program, so what it says is the
 * truth the analysis is held to.
 */
describe("the conversion methods of a program", () => {
  it.each(readdirSync(fixture("conversions")))(
    "are judged as Node.js runs them: %s",
    (name) => {
      const root = writeProject({
        "package.json": JSON.stringify({
          name: "@example/program",
          private: true,
          type: "module",
          dependencies: { lib: "1.0.0" },
        }),
        "tsconfig.json": JSON.stringify({
          compilerOptions: {
            strict: true,
            target: "es2023",
            module: "nodenext",
            noEmit: true,
            allowImportingTsExtensions: true,
            allowJs: true,
            noImplicitOverride: false,
          },
          include: ["**/*.ts", "**/*.js", "**/*.vue", "**/*.svelte"],
        }),
      });
      try {
        cpSync(fixture("conversions", name), root, { recursive: true });
        if (existsSync(join(root, "lib"))) {
          cpSync(join(root, "lib"), join(root, "node_modules", "lib"), { recursive: true });
        }
        const fates = fatesIn(root);
        const alone = READ_ALONE[name];
        if (alone !== undefined) {
          expect(fates).toEqual(alone);
          return;
        }
        const { stdout, stderr } = spawnSync(process.execPath, ["main.ts"], {
          cwd: root,
          encoding: "utf8",
        });
        const ran = new Set(/^RAN (.*)$/mu.exec(stdout)?.[1]?.split(","));
        expect(ran.size, stderr).toBeGreaterThan(0);
        const dead = Object.keys(fates).filter((method) => fates[method] === "dead");
        // A program names what ran by its class, or by the class and the method.
        const converted = (method: string): boolean =>
          ran.has(method) || ran.has(method.split(".")[0] ?? "");
        expect(dead.filter(converted)).toEqual([]);
        expect(
          Object.keys(fates).filter((method) => NEVER.test(method) && !dead.includes(method)),
        ).toEqual([]);
      } finally {
        rmSync(root, { recursive: true, force: true });
      }
    },
    60_000,
  );
});
