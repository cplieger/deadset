// The file tells the compiler of a member, beside a helper only a test calls.
declare global {
  interface Array<T> {
    readonly marked?: T;
  }
}

// extend is called by a test alone.
export function extend(names: string[]): boolean {
  return names.marked === undefined;
}
