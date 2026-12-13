import { spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { inject } from "vitest";
import type { Finding, Report } from "../src/contract/report.generated.ts";
import { isolatedDocument, type Serialization } from "./isolated.ts";

declare module "vitest" {
  export interface ProvidedContext {
    /** The host executable every test analyzes with. */
    readonly deadsetHost: string;
    /** The search path the host finds this package's worker on. */
    readonly deadsetPath: string;
  }
}

/** How one target is analyzed: under which configuration document, beside which consumers. */
export interface AnalyzedBy extends Serialization {
  /** The configuration document, the target's own `deadset.json` when absent. */
  readonly document?: string;
  /** The consumer directories loaded beside the target, none by default. */
  readonly consumers?: readonly string[];
}

/**
 * The report the host publishes for `target`, analyzed as TypeScript alone by the host
 * the global setup built and this package's worker staged beside it. The configuration
 * is `by.document`, else the target's own `deadset.json`, with serialization-contract
 * switched off unless `by` opts in, as `isolated` does; the run reads a copy of the
 * target holding that document, so the tree on disk is never written.
 */
export function reportOf(target: string, by: AnalyzedBy = {}): Report {
  const dir = mkdtempSync(join(tmpdir(), "deadset-ts-run-"));
  try {
    const own = join(target, "deadset.json");
    const given = by.document ?? (existsSync(own) ? readFileSync(own, "utf8") : undefined);
    let analyzed = resolve(target);
    if (given !== undefined) {
      analyzed = join(dir, "target");
      cpSync(target, analyzed, { recursive: true });
      const text = by.serialization === true ? given : isolatedDocument(given);
      writeFileSync(join(analyzed, "deadset.json"), text);
    }
    const args = ["analyze", `--target=${analyzed}`, "--languages=ts", "--formats=json"];
    if (by.consumers !== undefined && by.consumers.length > 0) {
      const scope = {
        target: { path: analyzed },
        consumers: by.consumers.map((path) => ({ path: resolve(target, path) })),
      };
      writeFileSync(join(dir, "scope.json"), JSON.stringify(scope));
      args.push(`--scope=${join(dir, "scope.json")}`);
    }
    const ran = spawnSync(inject("deadsetHost"), args, {
      cwd: dir,
      encoding: "utf8",
      maxBuffer: 1 << 30,
      env: { ...process.env, PATH: inject("deadsetPath") },
    });
    if (ran.status !== 0 && ran.status !== 1) {
      throw new Error(`deadset analyze ended with ${String(ran.status)}: ${ran.stderr}`);
    }
    return JSON.parse(ran.stdout) as Report;
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

/** Every finding the host publishes for `target`, in the report's order. */
export function hostFindings(target: string, by: AnalyzedBy = {}): readonly Finding[] {
  return reportOf(target, by).findings;
}
