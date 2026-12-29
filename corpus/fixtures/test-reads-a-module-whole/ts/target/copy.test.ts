import type * as Counter from "./counter.js";

declare function mock(
  path: string,
  make: (original: <T>() => Promise<T>) => Promise<object>,
): void;

mock("./counter.js", async (original) => ({
  ...(await original<typeof Counter>()),
  run: () => 1,
}));
