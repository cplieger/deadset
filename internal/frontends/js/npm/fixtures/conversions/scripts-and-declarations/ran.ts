/** The classes one of whose conversion methods ran. */
export const seen = new Set<string>();

export function ran(name: string): string {
  seen.add(name);
  return name;
}
