import { rmSync } from "node:fs";
import { readRunOf } from "./host.ts";
import { writeProject } from "./projects.ts";

/** What a run says of one conversion method: something calls it, something may, or nothing does. */
export type Fate = "used" | "possible" | "dead";

/** The methods the language or a serializer calls without naming them. */
const CONVERSION = /\.(?:toJSON|toString|toLocaleString|valueOf|\[Symbol\.toPrimitive\])$/u;

/**
 * What a run over the application tree below `root`, entered at `main.ts`, says of each
 * conversion method the tree declares, by the method's name, read in this process before
 * any sweep.
 */
export function fatesIn(root: string): Readonly<Record<string, Fate>> {
  const { run, files: facts } = readRunOf(root, {
    serialization: true,
    document: JSON.stringify({
      target: { kind: "application" },
      ts: { entry_files: ["main.ts"] },
    }),
  }).read.input;
  const used = new Set(
    run.exempt.flatMap((one) => (one.class === "serialization-contract" ? [one.id] : [])),
  );
  // What uses a method uses each override of it.
  for (const id of used) {
    for (const one of run.matrix.union.references) {
      if (one.from === id && one.resolution === "override") {
        used.add(one.to);
      }
    }
  }
  return Object.fromEntries(
    run.matrix.union.symbols
      .filter((symbol) => CONVERSION.test(symbol.name))
      .map(({ id, name }) => [
        name,
        used.has(id) ? "used" : facts.erased?.has(id) === true ? "possible" : "dead",
      ]),
  );
}

/** {@link fatesIn} of the tree `files` writes. */
export function fatesOf(files: Readonly<Record<string, string>>): Readonly<Record<string, Fate>> {
  const root = writeProject({
    "package.json": JSON.stringify({ name: "@example/tree", private: true, type: "module" }),
    ...files,
  });
  try {
    return fatesIn(root);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}
