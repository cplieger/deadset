import { readFileSync, rmSync } from "node:fs";
import { join } from "node:path";
import { nodeHost } from "../bin/node-host.ts";
import type { ResolvedConfig } from "../src/config.ts";
import { resolve } from "../src/resolve.ts";
import { run, type Writer } from "../src/run.ts";
import type { CompletedFinding } from "../src/finding.ts";
import { emitterInputOf, findingsOf } from "./emitter-input.ts";
import { writeProject } from "./projects.ts";

/**
 * Whether a helper sweeps with serialization-contract on. Off by default: under it any
 * program that logs or serializes a value holds every data member back, so a test of
 * another rule would read that class instead of its own. The class's tests, its open
 * retention's integration tests and the runtime oracle opt in.
 */
export interface Serialization {
  readonly serialization?: boolean;
}

/** `config` with serialization-contract switched off, unless `by` opts in. */
export function isolated(config: ResolvedConfig, by: Serialization = {}): ResolvedConfig {
  if (by.serialization === true || config.exemptions.disabled.includes("serialization-contract")) {
    return config;
  }
  return {
    ...config,
    exemptions: {
      ...config.exemptions,
      disabled: [...config.exemptions.disabled, "serialization-contract"],
    },
  };
}

/** A configuration document with serialization-contract switched off, as `isolated` does. */
export function isolatedDocument(text: string): string {
  const document = JSON.parse(text) as { exemptions?: { disabled?: string[] } };
  const disabled = document.exemptions?.disabled ?? [];
  if (disabled.includes("serialization-contract")) {
    return text;
  }
  return JSON.stringify({
    ...document,
    exemptions: { ...document.exemptions, disabled: [...disabled, "serialization-contract"] },
  });
}

/** `resolve`, with serialization-contract switched off as `isolated` does. */
export function resolveIsolated(input: Parameters<typeof resolve>[0]): ReturnType<typeof resolve> {
  const resolved = resolve(input);
  return { ...resolved, config: isolated(resolved.config) };
}

/** A written tree whose configuration documents each switch serialization-contract off. */
export function isolatedFiles(files: Readonly<Record<string, string>>): Record<string, string> {
  return Object.fromEntries(
    Object.entries(files).map(([path, text]) => [
      path,
      path === "deadset.json" || path.endsWith("/deadset.json")
        ? `${isolatedDocument(text)}\n`
        : text,
    ]),
  );
}

/**
 * Each open retention `print-retained` prints for an application tree written from
 * `files` under the default configuration, serialization-contract on, as `<member> <site>
 * <detail>`, the tree removed afterwards. A `deadset.json` among `files` replaces the
 * default one; the integration tests of each test family read their own rule's shapes
 * through it, so the open retention the isolated tests switch off stays pinned.
 */
export function openRetained(files: Readonly<Record<string, string>>): readonly string[] {
  const root = writeProject({
    "package.json": JSON.stringify({ name: "@example/open", private: true, type: "module" }),
    "deadset.json": JSON.stringify({ target: { kind: "application" } }),
    ...files,
  });
  try {
    let out = "";
    const writer: Writer = {
      write: (text) => {
        out += text;
      },
    };
    const code = run(
      ["print-retained", `--target=${root}`],
      writer,
      { write: () => undefined },
      nodeHost(),
    );
    if (code !== 0) {
      throw new Error(`print-retained exited ${String(code)}`);
    }
    // A line is the declaration's reference and position, then each record's class, site
    // and detail.
    // A line is the declaration's reference and position, then each record's class, site
    // and detail.
    return out
      .split("\n")
      .map((line) => line.split("\t"))
      .flatMap(([id = "", , ...records]) =>
        Array.from({ length: Math.floor(records.length / 3) }, (_one, at) =>
          records.slice(at * 3, at * 3 + 3),
        )
          .filter(
            ([kind, , detail]) =>
              kind === "serialization-contract" && detail?.startsWith("open: ") === true,
          )
          .map(
            ([, site, detail]) => `${id.slice(id.indexOf("#") + 1)} ${site ?? ""} ${detail ?? ""}`,
          ),
      );
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

/** One finding as the differential compares it, and as it is shown. */
interface Keyed {
  readonly key: string;
  readonly shown: string;
}

/**
 * A finding's every field a reader sees: its subject's kind, reference and place among them,
 * and the identity of each root of its component, kind, reference and place, so a finding
 * moved between components reads as changed whether or not it is a root.
 */
function keyed(finding: CompletedFinding, roots: ReadonlyMap<string, readonly string[]>): Keyed {
  const { position, symbol } = finding;
  return {
    key: JSON.stringify([
      finding.code,
      symbol.kind,
      symbol.ref,
      symbol.holder ?? "",
      symbol.name,
      position.path,
      position.line,
      position.column,
      finding.confidence,
      finding.severity,
      finding.component.root,
      roots.get(finding.component.id) ?? [],
    ]),
    shown: `${finding.code} ${symbol.name}`,
  };
}

/** What the open retention changes over one tree: the findings it removes and adds. */
interface Filtered {
  /** Each finding, `<code> <subject>`, the run with the class off has and the default run lacks. */
  readonly removed: readonly string[];
  /** Each finding the default run has and the run with the class off lacks: none, ever. */
  readonly added: readonly string[];
}

/**
 * The findings an application tree written from `files` reports at the lowest confidence
 * with serialization-contract switched off and under the default configuration, compared.
 * The open retention filters the sweep's findings and seeds nothing, so the default run
 * reports the other run's findings less those of the data members it holds back, and no
 * other: each family's integration test reads its own rule's shape through this.
 */
export function openFiltered(files: Readonly<Record<string, string>>): Filtered {
  const root = writeProject({
    "package.json": JSON.stringify({ name: "@example/open", private: true, type: "module" }),
    "deadset.json": JSON.stringify({
      target: { kind: "application" },
      analysis: { min_confidence: "possible" },
      ts: { entry_files: ["main.ts"] },
    }),
    ...files,
  });
  try {
    const sweep = (by: Serialization): readonly Keyed[] => {
      const path = join(root, "deadset.json");
      const { config } = resolve({ repository: { text: readFileSync(path, "utf8"), label: path } });
      const at = {
        ...config,
        analysis: { ...config.analysis, min_confidence: "possible" as const },
      };
      const found = findingsOf(emitterInputOf(root, at, by));
      const roots = new Map<string, string[]>();
      for (const one of found.filter((finding) => finding.component.root)) {
        const { position, symbol } = one;
        const identity = `${symbol.kind} ${symbol.ref} ${position.path}:${String(position.line)}:${String(position.column)}`;
        roots.set(one.component.id, [...(roots.get(one.component.id) ?? []), identity].sort());
      }
      return found.map((finding) => keyed(finding, roots));
    };
    const off = sweep({});
    const on = sweep({ serialization: true });
    // A multiset difference over every field a reader sees, so a finding that moves,
    // doubles or changes confidence, severity or component root reads as one removed and
    // one added.
    const minus = (a: readonly Keyed[], b: readonly Keyed[]): string[] => {
      const left = [...b.map((one) => one.key)];
      return a.flatMap((one) => {
        const at = left.indexOf(one.key);
        if (at >= 0) {
          left.splice(at, 1);
          return [];
        }
        return [one.shown];
      });
    };
    return { removed: minus(off, on), added: minus(on, off) };
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}
