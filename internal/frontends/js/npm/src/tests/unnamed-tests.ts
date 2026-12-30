/**
 * The tests of a runner the analysis has no rule for: a file no other imports, whose top level
 * runs, and that is written with a test library. Only a test runner loads such a file, and
 * which one, by what configuration, is not needed to know it.
 */

import {
  isBindingElement,
  isCallExpression,
  isExpressionStatement,
  isFunctionDeclaration,
  isIdentifier,
  isPropertyAccessExpression,
  isVariableStatement,
  type BindingName,
  type Expression,
  type SourceFile,
} from "@typescript/native/ast";
import { specifierCandidates } from "../entries/configuration-files.ts";
import { relativeSpecifiers } from "../entries/static-module.ts";
import { importBindings } from "../import-bindings.ts";
import { isLiteralText } from "../index/sites.ts";
import { dirnamePath } from "../paths.ts";
import type { SourceFiles } from "../source-files.ts";
import { namesTestPackage } from "./support.ts";

/** The globals the runners that inject any register tests by. */
const REGISTERS: ReadonlySet<string> = new Set(["describe", "it", "suite", "test"]);

/** The name a call starts at: `describe` of `describe.only(...)`. */
function calledName(expression: Expression): string | undefined {
  let at = isCallExpression(expression) ? expression.expression : undefined;
  while (at !== undefined && (isPropertyAccessExpression(at) || isCallExpression(at))) {
    at = at.expression;
  }
  return at !== undefined && isIdentifier(at) ? at.text : undefined;
}

/** The names one declaration binds, through its patterns. */
function namesBoundBy(name: BindingName): readonly string[] {
  return isIdentifier(name)
    ? [name.text]
    : name.elements.flatMap((element) =>
        isBindingElement(element) && element.name !== undefined ? namesBoundBy(element.name) : [],
      );
}

/** Whether one file's top level runs and the file is written with a test library or its globals. */
function registersTests(file: SourceFile): boolean {
  const run = file.statements.filter(isExpressionStatement);
  if (run.length === 0) {
    return false;
  }
  if (file.imports.some((one) => isLiteralText(one) && namesTestPackage(one.text))) {
    return true;
  }
  const bound = new Set([
    ...importBindings(file).map((one) => one.text),
    ...file.statements.flatMap((statement) =>
      isVariableStatement(statement)
        ? statement.declarationList.declarations.flatMap(({ name }) => namesBoundBy(name))
        : isFunctionDeclaration(statement) && statement.name !== undefined
          ? [statement.name.text]
          : [],
    ),
  ]);
  return run.some(({ expression }) => {
    const name = calledName(expression);
    return name !== undefined && REGISTERS.has(name) && !bound.has(name);
  });
}

/** The files of one project that register tests and that none of its files imports. */
export function unnamedTests(files: SourceFiles): readonly SourceFile[] {
  const own = [...files.byName.values()];
  const candidates = own.filter(registersTests);
  if (candidates.length === 0) {
    return [];
  }
  const imported = new Set(
    own.flatMap((file) =>
      relativeSpecifiers(file).flatMap(
        (specifier) =>
          specifierCandidates(dirnamePath(file.fileName), specifier).find((path) =>
            files.byName.has(path),
          ) ?? [],
      ),
    ),
  );
  return candidates.filter((file) => !imported.has(file.fileName));
}
