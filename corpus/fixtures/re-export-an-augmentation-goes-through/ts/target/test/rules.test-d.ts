import type { Rules } from "../src/index.ts";

declare module "../src/index.ts" {
  interface Rules {
    readonly retry?: number;
  }
}

const rules: Rules = { retry: 1 };
console.log(rules.retry);
