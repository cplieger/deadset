// Nothing runs at the top of this file, so it is a helper nobody imports.
import { expect } from "chai";
export function same(a: unknown, b: unknown): void {
  expect(a).toBe(b);
}
