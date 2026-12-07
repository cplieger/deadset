/**
 * The names a program's written keys reach a checker property by. The compiler names a
 * private member by its source spelling, `#x`, which is also the name of a string key
 * `"#x"`, and keys it in its member tables by its class (`__#<class>@#x`,
 * https://github.com/microsoft/TypeScript/pull/65586). No key a program writes, whether a
 * string, a number or an identifier, reaches a private member, and neither does the
 * checker's lookup of a property by name, so a private member has no key name, and two
 * members of one name are told apart by their escaped names.
 */

import { escapeLeadingUnderscores } from "@typescript/native/ast";
import type { Symbol as TSSymbol } from "@typescript/native/sync";

/**
 * Whether one checker symbol is a private member: its escaped name begins `__#`, which the
 * escaped name of a string key never does, since a key's own leading `__` gains a third.
 */
export function isPrivateMember(symbol: TSSymbol): boolean {
  return symbol.escapedName.startsWith("__#");
}

/** A property's display name, or undefined for a private member, whose name no written key reaches. */
export function keyName(symbol: TSSymbol): string | undefined {
  return isPrivateMember(symbol) ? undefined : symbol.name;
}

/** The escaped name of the property a key of this text reaches, which no private member has. */
export function writtenKey(text: string): string {
  return escapeLeadingUnderscores(text);
}
