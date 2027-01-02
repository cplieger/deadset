import { make } from "./index.ts";

// Nothing names this one, and it checks nothing by standing here.
export const spare = make(4);

if (make(5).value !== 5) {
  throw new Error("make(5).value is not 5");
}
