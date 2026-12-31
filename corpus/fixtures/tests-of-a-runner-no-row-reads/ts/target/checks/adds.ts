// A runner loads this check: it imports an assertion library and nothing imports it.
import { expect } from "chai";
import { sum } from "./sum.ts";
expect(sum(1, 2)).toBe(3);
