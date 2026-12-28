import { describe, expect, it } from "vitest";
import { openFiltered } from "../../__test-helpers__/isolated.ts";

// The default configuration, serialization-contract on, over this family's own shape: the
// open retention removes only the findings of data members it holds back and adds none.
describe("the open retention under the default configuration", () => {
  it("removes only data-member findings, and adds none, over an entry file's export beside an unexported class", () => {
    expect(
      openFiltered({
        "main.ts":
          "class Inner { spare = 1; }\nexport function made(): number { return new Inner() === undefined ? 0 : 1; }\nfunction dead(): void {}\nconsole.log(made());\n",
      }),
    ).toEqual({ removed: ["DS1003 Inner.spare"], added: [] });
  }, 60_000);
});
