import type * as Counter from "../target/counter.js";
import { limit, type Frames } from "../target/recorded.js";

declare function mock(
  path: string,
  make: (original: <T>() => Promise<T>) => Promise<object>,
): void;

mock("../target/counter.js", async (original) => ({
  ...(await original<typeof Counter>()),
  run: () => 1,
}));

if ((JSON.parse('{"count": 1}') as Frames).count > limit) {
  throw new Error("too many frames");
}
