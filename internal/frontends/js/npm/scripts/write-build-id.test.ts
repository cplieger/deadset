import { describe, expect, it } from "vitest";
import { buildId, commitDigits, PLACEHOLDER } from "./write-build-id.ts";

const SHA = "0123456789abcdef0123456789abcdef01234567";

function checkout(dirty: boolean) {
  return { head: () => SHA, dirty: () => dirty };
}

describe("buildId", () => {
  it.each([
    ["a release version on a clean tree", "2.0.0-dev.63", false, "2.0.0-dev.63"],
    [
      "a release version on the tree its version edit dirtied",
      "2.0.0-dev.63",
      true,
      "2.0.0-dev.63",
    ],
    ["the placeholder on a clean tree", PLACEHOLDER, false, `devel+${SHA}`],
    ["the placeholder on a dirty tree", PLACEHOLDER, true, `devel+${SHA}+dirty`],
  ])("names %s", (_name, version, dirty, want) => {
    expect(buildId(version, checkout(dirty))).toBe(want);
  });

  it("names the 12-digit commit a pseudo-version stamps when told to", () => {
    expect(buildId(PLACEHOLDER, checkout(false), commitDigits("12"))).toBe(
      `devel+${SHA.slice(0, 12)}`,
    );
  });

  it("reads no checkout for a release version", () => {
    const unread = {
      head: () => {
        throw new Error("read");
      },
      dirty: () => {
        throw new Error("read");
      },
    };
    expect(buildId("1.0.0", unread)).toBe("1.0.0");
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
