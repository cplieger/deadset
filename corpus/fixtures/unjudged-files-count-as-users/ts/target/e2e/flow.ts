// The configuration beside this file cannot be built before the package is.
import { start } from "../dist/main.js";
import { label } from "../src/labels.ts";
if (label(start) === "") {
  throw new Error("no label");
}
