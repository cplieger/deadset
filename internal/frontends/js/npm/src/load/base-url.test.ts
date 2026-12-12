import { rmSync } from "node:fs";
import { afterAll, describe, expect, it } from "vitest";
import { baseUrlPaths } from "./plan.ts";

const roots: string[] = [];
afterAll(() => {
  for (const root of roots) {
    rmSync(root, { recursive: true, force: true });
  }
});

describe("the paths a baseUrl gives", () => {
  it("are none where no baseUrl is set, so the options' own paths stand", () => {
    expect(baseUrlPaths({ paths: { "@a/*": ["./a/*"] } })).toBeUndefined();
  });

  it("read each target against the baseUrl and look up every other specifier below it", () => {
    expect(
      baseUrlPaths({ baseUrl: "/repo/src", paths: { "@a/*": ["lib/*", "../shared/*"] } } as never),
    ).toEqual({ "*": ["/repo/src/*"], "@a/*": ["/repo/src/lib/*", "/repo/shared/*"] });
  });

  it("keep a star pattern the configuration writes itself", () => {
    expect(baseUrlPaths({ baseUrl: "/repo", paths: { "*": ["types/*"] } } as never)).toEqual({
      "*": ["/repo/types/*"],
    });
  });
});
