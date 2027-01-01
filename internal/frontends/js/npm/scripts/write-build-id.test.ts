import { describe, expect, it } from "vitest";
import { buildId, commitDigits } from "./write-build-id.ts";

const SHA = "0123456789abcdef0123456789abcdef01234567";

function checkout(dirty: boolean) {
  return { head: () => SHA, dirty: () => dirty };
}

describe("buildId", () => {
  it.each([
    ["a clean tree", false, `devel+${SHA}`],
    ["a dirty tree", true, `devel+${SHA}+dirty`],
  ])("names %s", (_name, dirty, want) => {
    expect(buildId(checkout(dirty))).toBe(want);
  });

  it("names the 12-digit commit a pseudo-version stamps when told to", () => {
    expect(buildId(checkout(false), commitDigits("12"))).toBe(`devel+${SHA.slice(0, 12)}`);
  });
});

describe("commitDigits", () => {
  it.each([[undefined], [""]])("takes every digit for %j", (value) => {
    expect(commitDigits(value)).toBeUndefined();
  });

  it.each([["40"], ["short"], [" 12"], ["12\n"]])("refuses %j", (value) => {
    expect(() => commitDigits(value)).toThrow(/BUILD_ID_DIGITS/);
  });
});
