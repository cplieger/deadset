import { readFileSync } from "node:fs";
import { expression } from "../src/text/expression.ts";
import { fixture } from "./fixtures.ts";

/**
 * The reference grammar as the contract publishes it, which the tests check this front
 * end's spellings against: the front end writes references, and the host alone reads
 * and checks the ones a document names.
 */

/**
 * The expressions the grammar page publishes for one language, read from the block it
 * prints them expanded in: one line naming the language and the forms that share the
 * expression, then the expression itself.
 */
export function publishedExpressions(language: string): string[] {
  const lines = readFileSync(fixture("contract", "grammar", "symbol-ref.md"), "utf8").split("\n");
  const found: string[] = [];
  lines.forEach((line, index) => {
    const head = /^(?<language>go|ts) (?<forms>[a-z-]+(?:, [a-z-]+)*)$/u.exec(line);
    const expression = lines[index + 1] ?? "";
    if (head?.groups?.["language"] === language && expression.startsWith("^")) {
      found.push(expression);
    }
  });
  return found;
}

const TS_FORMS = publishedExpressions("ts").map((one) => expression(one));

/** Whether one string is a TypeScript reference in a form the published grammar admits. */
export function isRef(value: string): boolean {
  return value.isWellFormed() && TS_FORMS.some((form) => form.test(value));
}
