import { expect } from "vitest";

import type { Shape } from "./shaped.js";

export function shaped(text: string): void {
  expect((JSON.parse(text) as Shape).count);
}
