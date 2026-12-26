/**
 * How a snapshot reads component files: a file-system layer that never reaches the disk gives
 * every configuration the snapshot opens a `contentMappers` member naming this analyzer's own
 * mapper, or none, in place of any the configuration declares, because a configuration's own
 * member wins over one it extends. The mapper resolves as a package linked into the
 * `node_modules` beside each configuration, to a directory holding only its manifest.
 */

import {
  isExpressionStatement,
  isIdentifier,
  isObjectLiteralExpression,
  isPropertyAssignment,
  isStringLiteral,
  type Node,
  type SourceFile,
} from "@typescript/native/ast";
import type { CreateSnapshotParams } from "@typescript/native/sync";
import type { Host } from "./host.ts";
import { INSTALLED_PACKAGES } from "./fs/manifest.ts";
import { dirnamePath, joinPath } from "./paths.ts";
import { PRODUCT } from "./product.ts";

/** The name the mapper's manifest declares and every configuration's entry names. */
const MAPPER_PACKAGE = `${PRODUCT}-component-files`;

/** The file system one snapshot is created with. */
type SnapshotFileSystem = NonNullable<CreateSnapshotParams["fileSystem"]>;

/** The manifest of the mapper's package, which runs `command`. */
export function mapperManifest(command: readonly string[]): string {
  return `${JSON.stringify(
    {
      name: MAPPER_PACKAGE,
      version: "0.0.0",
      private: true,
      typescript: { contentMapper: { exec: command } },
    },
    null,
    2,
  )}\n`;
}

/** Reads one configuration's text as the compiler's parser reads it. */
export type ParseConfiguration = (text: string) => SourceFile;

/**
 * The object a configuration's text holds and that object's members, or nothing where the text
 * is empty.
 *
 * The compiler also reads a member out of an array's object and out of a computed name, and
 * runs the mapper it names, so any member that is not a plain name and its value throws.
 */
export function configurationMembers(file: SourceFile):
  | {
      readonly object: Node;
      readonly members: readonly (readonly [name: string, value: Node])[];
    }
  | undefined {
  const statement = file.statements[0];
  if (statement === undefined) {
    return undefined;
  }
  const object = isExpressionStatement(statement) ? statement.expression : undefined;
  if (object === undefined || !isObjectLiteralExpression(object)) {
    throw new Error("it holds something other than one object");
  }
  const members = object.properties.map((member) => {
    if (
      isPropertyAssignment(member) &&
      (isStringLiteral(member.name) || isIdentifier(member.name))
    ) {
      return [member.name.text, member.initializer] as const;
    }
    const line = file.text.slice(0, member.getStart()).split("\n").length;
    throw new Error(`line ${String(line)} holds something other than a name and its value`);
  });
  return { object, members };
}

/**
 * One configuration's text with the value of every top-level `contentMappers` member set to
 * `mappers`, or the member written first where it has none. Every line keeps its number.
 */
export function withContentMappers(
  text: string,
  mappers: unknown,
  parse: ParseConfiguration,
): string {
  const read = configurationMembers(parse(text));
  if (read === undefined) {
    return text;
  }
  const value = JSON.stringify(mappers);
  const declared = read.members.filter(([name]) => name === "contentMappers");
  if (declared.length === 0) {
    const at = read.object.getStart() + 1;
    const rest = read.members.length === 0 ? "" : ",";
    return `${text.slice(0, at)}"contentMappers":${value}${rest}${text.slice(at)}`;
  }
  return declared.reduceRight(
    (edited, [, held]) =>
      edited.slice(0, held.getStart()) +
      value +
      edited.slice(held.getStart(), held.end).replace(/[^\n]+/gu, "") +
      edited.slice(held.end),
    text,
  );
}

/** This analyzer's mapper: the extensions it reads and the directory of its package. */
interface ComponentMapper {
  readonly extensions: readonly string[];
  readonly packageDirectory: string;
}

/**
 * The layer one snapshot is created with: every configuration named carrying `mapper`, its
 * package linked beside it, or no mapper at all where `mapper` is absent. A configuration
 * `written` holds is that text, which exists nowhere else; any other is read through the host.
 */
export function componentLayer(
  host: Host,
  configFiles: readonly string[],
  mapper: ComponentMapper | undefined,
  parse: ParseConfiguration,
  written: ReadonlyMap<string, string> = new Map(),
): SnapshotFileSystem {
  const mappers =
    mapper === undefined ? [] : [{ package: MAPPER_PACKAGE, extensions: [...mapper.extensions] }];
  const files: Record<string, string> = {};
  const symlinks: Record<string, { target: string; host: boolean }> = {};
  for (const configFile of configFiles) {
    files[configFile] = withContentMappers(
      written.get(configFile) ?? host.readFile(configFile),
      mappers,
      parse,
    );
    if (mapper !== undefined) {
      symlinks[joinPath(dirnamePath(configFile), INSTALLED_PACKAGES, MAPPER_PACKAGE)] = {
        target: mapper.packageDirectory,
        host: true,
      };
    }
  }
  return { kind: "layer", files, symlinks };
}
