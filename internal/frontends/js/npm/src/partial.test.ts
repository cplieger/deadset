import { describe, expect, it } from "vitest";
import { partialNotes } from "./partial.ts";

function dropped(id: string): { id: string; configFile: string; error: string } {
  return { id, configFile: `/work/${id}/tsconfig.json`, error: `${id} cannot be read` };
}

describe("the notes on a partial run", () => {
  it("name each dropped configuration once, in ascending order of its name", () => {
    const notes = partialNotes(["d", "b", "e", "a", "c"].map(dropped));

    expect(notes).toEqual(
      ["a", "b", "c", "d", "e"].map(
        (id) =>
          `the derived configuration ${id} was not built and is not analyzed: ${id} cannot be read`,
      ),
    );
  });
});
