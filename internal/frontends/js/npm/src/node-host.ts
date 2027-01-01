import { randomBytes } from "node:crypto";
import {
  closeSync,
  fchmodSync,
  fsyncSync,
  mkdtempSync,
  openSync,
  readdirSync,
  readFileSync,
  readSync,
  realpathSync,
  renameSync,
  rmSync,
  statSync,
  writeSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, extname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { DirectoryEntry, Host, PathKind, TemporaryDirectory } from "./host.ts";
import { PRODUCT, UNNUMBERED } from "./product.ts";

/** The name the manifest of this package declares. */
const PACKAGE_NAME = `@cplieger/${PRODUCT}`;

/** The identity a worker that was never packed names, which no host's equals. */
const UNBUILT = "unbuilt";

/**
 * One manifest, or undefined where nothing readable is at that path: a file that
 * cannot be read or parsed is not one that declares this package, so the walk
 * passes it and the failure is the search's.
 */
function manifestAt(path: string): { name?: unknown; version?: unknown } | undefined {
  let parsed: unknown;
  try {
    parsed = JSON.parse(readFileSync(path, "utf8"));
  } catch {
    return undefined;
  }
  return typeof parsed === "object" && parsed !== null ? parsed : undefined;
}

/**
 * The directory of the package this file is part of, the nearest at or above it whose
 * manifest declares this package: a checkout resolves this file to the manifest one
 * directory up, the emitted tree resolves the emitted copy two directories up, and
 * neither depth is written down.
 */
function packageRoot(): string {
  const from = dirname(fileURLToPath(import.meta.url));
  for (let at = from; ; at = dirname(at)) {
    if (manifestAt(join(at, "package.json"))?.name === PACKAGE_NAME) {
      return at;
    }
    if (dirname(at) === at) {
      throw new Error(`no package.json declaring ${PACKAGE_NAME}, from ${from} up to ${at}`);
    }
  }
}

/**
 * The build identity of this package: the version a release gave it, which may be written
 * after the pack, else the commit `src/build-id.json` names, which `prepack` writes. A
 * checkout that was never packed has neither and names {@link UNBUILT}.
 */
export function buildIdentity(): string {
  const root = packageRoot();
  const version = manifestAt(join(root, "package.json"))?.version;
  if (typeof version === "string" && version !== UNNUMBERED) {
    return version;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(readFileSync(join(root, "src", "build-id.json"), "utf8"));
  } catch {
    return UNBUILT;
  }
  const build = (parsed as { build?: unknown } | null)?.build;
  return typeof build === "string" ? build : UNBUILT;
}

/** The mode every document the command writes carries. */
const DOCUMENT_MODE = 0o644;

/**
 * Writes one document through a temporary file in the same directory, piece by piece,
 * flushed and then renamed into place, so a run that dies partway leaves no truncated
 * document at the path.
 */
function writeAtomically(path: string, pieces: Iterable<string>): void {
  const temporary = join(dirname(path), `.${basename(path)}.${randomBytes(6).toString("hex")}`);
  const fd = openSync(temporary, "wx", DOCUMENT_MODE);
  try {
    try {
      fchmodSync(fd, DOCUMENT_MODE);
      for (const piece of pieces) {
        const bytes = Buffer.from(piece, "utf8");
        for (let written = 0; written < bytes.length;) {
          written += writeSync(fd, bytes, written);
        }
      }
      fsyncSync(fd);
    } finally {
      closeSync(fd);
    }
    renameSync(temporary, path);
  } catch (error: unknown) {
    rmSync(temporary, { force: true });
    throw error;
  }
}

/** The most bytes one file of the target may hold, so none fills the memory. */
const SOURCE_MAX_BYTES = 128 * 1024 * 1024;

/** The text of a whole regular file, refused past {@link SOURCE_MAX_BYTES}. */
function readWhole(path: string): string {
  const held = statSync(path);
  if (!held.isFile()) {
    throw new Error(`${path} is not a regular file`);
  }
  if (held.size > SOURCE_MAX_BYTES) {
    throw new Error(`${path} is larger than ${String(SOURCE_MAX_BYTES)} bytes`);
  }
  return readHead(path, held.size);
}

/** The text of a file's first `limit` bytes, or of all of it where it holds fewer. */
function readHead(path: string, limit: number): string {
  const bytes = Buffer.alloc(limit);
  const fd = openSync(path, "r");
  try {
    let held = 0;
    for (let got = -1; got !== 0 && held < limit; held += got) {
      got = readSync(fd, bytes, held, limit - held, null);
    }
    return bytes.toString("utf8", 0, held);
  } finally {
    closeSync(fd);
  }
}

/** A new directory under the platform's temporary directory. */
function temporaryDirectory(): TemporaryDirectory {
  const path = mkdtempSync(join(tmpdir(), `${PRODUCT}-mapper-`));
  return {
    path,
    remove: () => {
      rmSync(path, { recursive: true, force: true });
    },
  };
}

/**
 * The worker entry of this package run as the mapper, in this file's form: the emitted
 * tree runs the emitted entry and a checkout runs the source through the runtime's own
 * type stripping.
 */
function componentMapperCommand(): readonly string[] {
  const here = fileURLToPath(import.meta.url);
  return [
    process.execPath,
    join(dirname(here), "..", "bin", `${PRODUCT}${extname(here)}`),
    "component-mapper",
  ];
}

/**
 * The filesystem of the platform the worker runs on.
 *
 * It is the one module that names the platform: everything the analysis is made of
 * takes the filesystem as a parameter, so a consumer compiling the published
 * sources needs the compiler's types and nothing else.
 */
export function nodeHost(): Host {
  return {
    workingDirectory: () => process.cwd(),
    readFile: (path, limit) => (limit === undefined ? readWhole(path) : readHead(path, limit)),
    readDirectory: (path): readonly DirectoryEntry[] =>
      readdirSync(path, { withFileTypes: true }).map((entry) => ({
        name: entry.name,
        directory: entry.isDirectory(),
      })),
    kindOf: (path): PathKind => {
      const stat = statSync(path, { throwIfNoEntry: false });
      if (stat === undefined) {
        return "absent";
      }
      if (stat.isDirectory()) {
        return "directory";
      }
      return stat.isFile() ? "file" : "other";
    },
    realPath: (path) => realpathSync(path),
    writeDocument: writeAtomically,
    temporaryDirectory,
    componentMapperCommand,
  };
}
