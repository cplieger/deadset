import { describe, expect, it } from "vitest";
import { analyzeProject } from "../__test-helpers__/projects.ts";

const LOAD_TIMEOUT = 60_000;

/** The files, by name, that the program's one module reaches by the path it writes. */
function reached(...lines: readonly string[]): string[] {
  const { references } = analyzeProject(
    {
      "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
      "tsconfig.json": `${JSON.stringify({
        compilerOptions: { target: "ESNext", module: "NodeNext", allowJs: true, noEmit: true },
        include: ["src"],
      })}\n`,
      "src/main.js": `${lines.join("\n")}\n`,
      "src/job.js": "export const job = 1;\n",
      "src/jobs/deep.js": "export const deep = 1;\n",
    },
    { references: { testFiles: [] } },
  );
  return [
    ...new Set(
      references
        .flatMap((project) => project.references)
        .filter((one) => one.use === "evaluation" && one.position.path === "src/main.js")
        .map((one) => one.to.replace(/^src\/|(?:\.js)?[#:].*$/gu, "")),
    ),
  ];
}

describe("a path of the file's own directory", () => {
  it.each([
    ["a join of __dirname", "fork(join(__dirname, 'job.js'));", ["job"]],
    [
      "a resolve of several parts",
      "load(path.resolve(__dirname, 'jobs', 'deep.js'));",
      ["jobs/deep"],
    ],
    ["import.meta.dirname", "load(join(import.meta.dirname, './job.js'));", ["job"]],
    ["a template", "load(`${__dirname}/jobs/deep.js`);", ["jobs/deep"]],
    ["a sum", "load(__dirname + '/job.js');", ["job"]],
    ["a computed part", "load(join(__dirname, name));", []],
    ["another directory", "load(join(base, 'job.js'));", []],
    ["a directory", "load(join(__dirname, 'jobs'));", []],
    ["the file itself", "load(join(__dirname, 'main.js'));", []],
  ])(
    "reaches a file by %s",
    (_, line, files) => {
      expect(reached(line)).toEqual(files);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is known through the name an ES module gives it",
    () => {
      const computed = "const here = path.dirname(fileURLToPath(import.meta.url));";

      expect(reached(computed, "load(join(here, 'job.js'));")).toEqual(["job"]);
      expect(
        reached("let here = import.meta.dirname;", "here = other;", "load(join(here, 'job.js'));"),
      ).toEqual([]);
      expect(reached("const __dirname = elsewhere;", "load(join(__dirname, 'job.js'));")).toEqual(
        [],
      );
    },
    LOAD_TIMEOUT,
  );
});
