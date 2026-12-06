import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it, onTestFinished } from "vitest";
import { openFiltered } from "../../__test-helpers__/isolated.ts";
import { nodeHost } from "../../bin/node-host.ts";
import { emitterInputOf } from "../../__test-helpers__/emitter-input.ts";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";
import { runRoots } from "../analysis.ts";
import {
  configurationModuleForm,
  dependenciesNamed,
  documentStrings,
  isConfigurationDocumentName,
} from "./configuration-files.ts";
import { EMITTERS } from "../findings/emitters.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";

const TARGET = fixture("projects", "configuration-files");

/** The fixture's configuration, resolved from its own document. */
function configOf(target: string): ReturnType<typeof resolve> {
  const document = join(target, "deadset.json");
  return resolve({ repository: { text: readFileSync(document, "utf8"), label: document } });
}

/** The configuration of a written application, which applies no configuration rule of its own. */
const APPLICATION = '{ "target": { "kind": "application" } }';

/**
 * The same application declaring its root `tsconfig.json` as its one project, so no program
 * is formed for its JavaScript files.
 */
const DECLARED =
  '{ "target": { "kind": "application" }, "analysis": { "configurations": [{ "id": "app", "project": "tsconfig.json" }] } }';

/** Every file root of one target a configuration rule makes, as `path kind source`. */
function fileRoots(target: string, repository?: string): string[] {
  const host = nodeHost();
  const { config, provenance } =
    repository === undefined
      ? configOf(target)
      : resolve({ repository: { text: repository, label: "deadset.json" } });
  const answer = runRoots(
    openEngine({ collectTiming: false }),
    host,
    scopeForDir(host, target),
    config,
    provenance,
  );
  return answer.roots
    .filter((root) => root.kind.startsWith("configuration-") && root.ref.endsWith("#"))
    .map((root) => `${root.position.path} ${root.kind} ${root.source}`);
}

/** The declared dependencies of one target the target does not need, by name. */
function unusedOf(target: string, repository?: string): string[] {
  const emit = EMITTERS.get("dependencies-and-module-machinery");
  const { config } =
    repository === undefined
      ? configOf(target)
      : resolve({ repository: { text: repository, label: "deadset.json" } });
  return emit === undefined
    ? []
    : emit(emitterInputOf(target, config)).map((finding) => finding.symbol.name);
}

/** A project written for one case, removed when the case ends. */
function written(files: Readonly<Record<string, string>>): string {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  return root;
}

describe("the names of configuration files", () => {
  it.each([
    ["vite.config.ts", "<stem>.config.<ext>"],
    ["my-tool.config.mts", "<stem>.config.<ext>"],
    ["tool_2.config.cjs", "<stem>.config.<ext>"],
    ["vitest.stryker.config.js", "<stem>.<qualifier>.config.<ext>"],
    ["app.e2e-ci.config.cts", "<stem>.<qualifier>.config.<ext>"],
    [".eslintrc.cjs", ".<stem>rc.<ext>"],
    [".prettierrc.mjs", ".<stem>rc.<ext>"],
    [".babelrc.js", ".<stem>rc.<ext>"],
  ])("reads %s as a configuration module of the form %s", (name, form) => {
    expect(configurationModuleForm(name)).toBe(form);
  });

  it.each([
    "vite.config.json",
    "vite.config.d.ts",
    "vite.config.tsx",
    "three.part.name.config.ts",
    "tool.configs.ts",
    ".tool.config.ts",
    ".toolrc.ts",
    ".rc.js",
    "tool config.ts",
  ])("reads %s as no configuration module", (name) => {
    expect(configurationModuleForm(name)).toBeUndefined();
  });

  it.each(["tool.config.json", "tool.lint.config.json", ".toolrc", ".toolrc.json"])(
    "reads %s as a JSON configuration file",
    (name) => {
      expect(isConfigurationDocumentName(name)).toBe(true);
    },
  );

  it.each([
    "tool.config.jsonc",
    ".toolrc.yaml",
    "package.json",
    "tsconfig.json",
    "three.part.name.config.json",
    "tool.config.ts",
  ])("reads %s as no JSON configuration file", (name) => {
    expect(isConfigurationDocumentName(name)).toBe(false);
  });
});

describe("the strings of a JSON configuration file", () => {
  it("are its string values at any depth, and never a member's name", () => {
    expect(
      documentStrings({
        "member-name": "value",
        list: ["first", { deep: "second" }],
        number: 1,
        flag: true,
        empty: null,
      }),
    ).toEqual(["value", "first", "second"]);
  });
});

describe("a string that names a dependency", () => {
  const declared = ["dep", "dep-other", "@scope/name"];

  it.each([
    ["dep", ["dep"]],
    ["dep/sub/path", ["dep"]],
    ["dep-other", ["dep-other"]],
    ["@scope/name", ["@scope/name"]],
    ["@scope/name/sub", ["@scope/name"]],
    ["depx", []],
    ["dep-other-tool", []],
    ["@scope", []],
    ["./dep", []],
  ])("reads %s as a use of %j", (text, used) => {
    expect(dependenciesNamed(text, declared)).toEqual(used);
  });
});

describe("the configuration files of a project", () => {
  it("root each configuration module and each own file a string of a configuration file names", () => {
    expect(fileRoots(TARGET)).toEqual([
      ".toolrc.cjs configuration-file .<stem>rc.<ext>",
      "src/bare.ts configuration-string ./src/bare",
      "src/emitted.ts configuration-string ./src/emitted.js",
      "src/json-list.ts configuration-string ./src/json-list.ts",
      "src/json-value.ts configuration-string ./src/json-value.ts",
      "src/named.ts configuration-string ./src/named.ts",
      "src/qualified.ts configuration-string ./src/qualified.ts",
      "src/rc-json.ts configuration-string ./src/rc-json.ts",
      "src/rc-module.ts configuration-string ./src/rc-module.ts",
      "src/template.ts configuration-string ./src/template.ts",
      "src/unprefixed.ts configuration-string src/unprefixed.ts",
      "src/up.ts configuration-string ../src/up.ts",
      "sub/inner.config.ts configuration-file <stem>.config.<ext>",
      "tool.config.ts configuration-file <stem>.config.<ext>",
      "tool.lint.config.mts configuration-file <stem>.<qualifier>.config.<ext>",
    ]);
  });

  it.each([
    ["src/pattern-one.ts", "a string holding a wildcard"],
    ["src/substituted.ts", "a template literal with a substitution"],
    ["src/no-manifest.ts", "a string of a configuration name in a directory with no manifest"],
    [
      "src/no-manifest-json.ts",
      "a string of a JSON configuration name in a directory with no manifest",
    ],
    ["src/too-many-parts.ts", "a string of a name with two qualifiers"],
    ["src/configs.ts", "a string of a name that is no configuration form"],
    ["src/rc-typescript.ts", "a string of an rc module with a TypeScript extension"],
    ["src/broken.ts", "a string of a JSON configuration file that does not parse"],
  ])("roots nothing for %s, %s", (path) => {
    expect(fileRoots(TARGET).filter((line) => line.startsWith(`${path} `))).toEqual([]);
  });

  it("uses each dependency the manifest beside a configuration file declares that one of its strings spells", () => {
    expect(unusedOf(TARGET)).toEqual([
      "dep-broken",
      "dep-member",
      "dep-nested",
      "dep-nested-json",
      "dep-prefix",
      "dep-root-only",
      "dep-substituted",
    ]);
  });
});

describe("a configuration file no program holds", () => {
  it("reads the modules it imports by a relative specifier and no other file it imports", () => {
    const root = writeProject({
      "package.json":
        '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "devDependencies": { "@example/kit": "1.0.0", "@example/used": "1.0.0" } }\n',
      "src/main.ts": "export const main = 1;\n",
      "tool.config.mjs":
        'import manifest from "./package.json" with { type: "json" };\nimport shared from "./tool.shared.mjs";\nexport default [manifest.name, ...shared];\n',
      "tool.shared.mjs": 'import used from "@example/used";\nexport default [used];\n',
    });
    try {
      const { config } = resolve({
        repository: { text: DECLARED, label: "deadset.json" },
      });
      const emit = EMITTERS.get("dependencies-and-module-machinery");
      const unused =
        emit === undefined
          ? []
          : emit(emitterInputOf(root, config)).map((finding) => finding.symbol.name);
      expect(unused).toEqual(["@example/kit"]);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  it("reads no file a relative specifier reaches in node_modules or outside the target root", () => {
    const root = writeProject({
      "app/package.json":
        '{ "name": "@example/app", "type": "module", "main": "./main.ts", "devDependencies": { "@example/installed": "1.0.0", "@example/outside": "1.0.0", "@example/project": "1.0.0" } }\n',
      "app/main.ts": "export const main = 1;\n",
      "app/tsconfig.json":
        '{ "compilerOptions": { "strict": true, "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true }, "include": ["*.ts"] }\n',
      "app/lint.config.mjs":
        'export { a } from "./node_modules/@example/kit/rules.js";\nexport { b } from "../shared/rules.mjs";\nexport { c } from "./lint/rules.mjs";\n',
      "app/node_modules/@example/kit/rules.js":
        'export const a = { plugin: "@example/installed" };\n',
      "shared/rules.mjs": 'export const b = { plugin: "@example/outside" };\n',
      "app/lint/rules.mjs": 'export const c = { plugin: "@example/project" };\n',
    });
    try {
      const { config } = resolve({
        repository: { text: DECLARED, label: "deadset.json" },
      });
      const emit = EMITTERS.get("dependencies-and-module-machinery");
      const unused =
        emit === undefined
          ? []
          : emit(emitterInputOf(join(root, "app"), config)).map((finding) => finding.symbol.name);
      expect(unused).toEqual(["@example/installed", "@example/outside"]);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
});

describe("a configuration file no program holds", () => {
  it("is read from each directory of an own file below the target root that holds a manifest, and from no other", () => {
    const root = written({
      "package.json": '{ "name": "@example/app", "type": "module" }\n',
      "src/main.ts": "export const main = 1;\n",
      "sub/package.json": '{ "name": "@example/sub", "type": "module" }\n',
      "sub/inner.ts": "export const inner = 1;\n",
      "sub/.toolrc.json": '{ "entry": "./json-named.ts" }\n',
      "sub/tool.config.mjs": 'export default { entry: "./module-named.ts" };\n',
      "sub/json-named.ts": "export const named = 1;\n",
      "sub/module-named.ts": "export const named = 1;\n",
      "bare/inner.ts": "export const inner = 1;\n",
      "bare/.toolrc.json": '{ "entry": "./json-bare.ts" }\n',
      "bare/tool.config.mjs": 'export default { entry: "./module-bare.ts" };\n',
      "bare/json-bare.ts": "export const bare = 1;\n",
      "bare/module-bare.ts": "export const bare = 1;\n",
    });

    expect(fileRoots(root, DECLARED)).toEqual([
      "sub/json-named.ts configuration-string ./json-named.ts",
      "sub/module-named.ts configuration-string ./module-named.ts",
    ]);
  });

  it("is never read from a directory above the target root", () => {
    const root = written({
      "package.json": '{ "name": "@example/outer", "type": "module" }\n',
      ".toolrc.json": '{ "entry": "./app/src/above-json.ts" }\n',
      "tool.config.mjs": 'export default { entry: "./app/src/above-module.ts" };\n',
      "app/package.json": '{ "name": "@example/app", "type": "module" }\n',
      "app/tsconfig.json":
        '{ "compilerOptions": { "strict": true, "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true }, "include": ["src/**/*.ts"] }\n',
      "app/.toolrc.json": '{ "entry": "./src/beside.ts" }\n',
      "app/src/main.ts": "export const main = 1;\n",
      "app/src/beside.ts": "export const beside = 1;\n",
      "app/src/above-json.ts": "export const above = 1;\n",
      "app/src/above-module.ts": "export const above = 1;\n",
    });

    expect(fileRoots(join(root, "app"), DECLARED)).toEqual([
      "src/beside.ts configuration-string ./src/beside.ts",
    ]);
  });

  it("reads each module once however its imports cycle, and never a file the program holds", () => {
    const root = written({
      "package.json":
        '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "devDependencies": { "@example/cycled": "1.0.0", "@example/held": "1.0.0" } }\n',
      "src/main.ts": "export const main = 1;\n",
      "src/held.ts": 'export const held = "@example/held";\n',
      "tool.config.mjs":
        'import shared from "./tool.shared.mjs";\nimport { held } from "./src/held.ts";\nexport default [shared, held];\n',
      "tool.shared.mjs":
        'import config from "./tool.config.mjs";\nexport default ["@example/cycled", config];\n',
    });

    expect(unusedOf(root, DECLARED)).toEqual(["@example/held"]);
  });

  it("follows a JavaScript extension of a relative specifier to its TypeScript counterpart", () => {
    const root = written({
      "package.json": '{ "name": "@example/app", "type": "module" }\n',
      "tsconfig.json":
        '{ "compilerOptions": { "strict": true, "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true }, "include": ["src/**/*.ts"] }\n',
      "src/main.ts": "export const main = 1;\n",
      "tool.config.mjs":
        'export { rules } from "./lint/rules.js";\nexport { style } from "./lint/style.mjs";\n',
      "lint/rules.ts": 'export const rules = { entry: "../src/by-rules.ts" };\n',
      "lint/style.mts": 'export const style = "../src/by-mts.ts";\n',
      "lint/style.ts": 'export const style = "../src/by-ts.ts";\n',
      "src/by-rules.ts": "export const one = 1;\n",
      "src/by-mts.ts": "export const one = 1;\n",
      "src/by-ts.ts": "export const one = 1;\n",
    });

    expect(fileRoots(root, DECLARED)).toEqual([
      "src/by-mts.ts configuration-string ../src/by-mts.ts",
      "src/by-rules.ts configuration-string ../src/by-rules.ts",
    ]);
  });
});

describe("a configuration module a program formed for JavaScript files holds", () => {
  it("is a root, and roots each file its strings and the strings of the modules it imports name", () => {
    const root = written({
      "package.json": '{ "name": "@example/app", "type": "module" }\n',
      "tsconfig.json":
        '{ "compilerOptions": { "strict": true, "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true }, "include": ["src/**/*.ts"] }\n',
      "src/main.ts": "export const main = 1;\n",
      "tool.config.mjs":
        'export { rules } from "./lint/rules.js";\nexport { style } from "./lint/style.mjs";\n',
      "lint/rules.ts": 'export const rules = { entry: "../src/by-rules.ts" };\n',
      "lint/style.mts": 'export const style = "../src/by-mts.ts";\n',
      "lint/style.ts": 'export const style = "../src/by-ts.ts";\n',
      "src/by-rules.ts": "export const one = 1;\n",
      "src/by-mts.ts": "export const one = 1;\n",
      "src/by-ts.ts": "export const one = 1;\n",
    });

    expect(fileRoots(root, APPLICATION)).toEqual([
      "lint/rules.ts configuration-string ./lint/rules.js",
      "lint/style.mts configuration-string ./lint/style.mjs",
      "src/by-mts.ts configuration-string ../src/by-mts.ts",
      "src/by-rules.ts configuration-string ../src/by-rules.ts",
      "tool.config.mjs configuration-file <stem>.config.<ext>",
    ]);
  });
});

describe("a string of a configuration file", () => {
  it("names no file when it is empty or absolute", () => {
    const root = written({
      "package.json": '{ "name": "@example/app", "type": "module" }\n',
      "src/main.ts": "export const main = 1;\n",
      "src/named.ts": "export const named = 1;\n",
      "src/absolute.ts": "export const absolute = 1;\n",
      "lib.ts": "export const lib = 1;\n",
      "lib/package.json": '{ "name": "@example/lib", "type": "module" }\n',
      "lib/inner.ts": "export const inner = 1;\n",
    });
    writeFileSync(
      join(root, "lib", ".toolrc.json"),
      JSON.stringify({ entries: ["", join(root, "src", "absolute.ts"), "../src/named.ts"] }),
    );

    expect(fileRoots(root, APPLICATION)).toEqual([
      "src/named.ts configuration-string ../src/named.ts",
    ]);
  });
});

describe("a configuration file a script names by its configuration flag", () => {
  const TSCONFIG =
    '{ "compilerOptions": { "strict": true, "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true }, "include": ["src/**/*.ts"] }\n';

  /** The dependencies the run over `target` below a project of `files` reports unused. */
  const unusedIn = (files: Readonly<Record<string, string>>, target: string): string[] => {
    const root = writeProject(files);
    try {
      const { config } = resolve({
        repository: { text: '{ "target": { "kind": "application" } }', label: "deadset.json" },
      });
      const emit = EMITTERS.get("dependencies-and-module-machinery");
      return emit === undefined
        ? []
        : emit(emitterInputOf(join(root, target), config)).map((finding) => finding.symbol.name);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  };

  it("is read for its strings against each manifest that reaches it, and so is a file in a parent directory it names", () => {
    expect(
      unusedIn(
        {
          "package.json":
            '{ "name": "@example/root", "private": true, "workspaces": ["app"], "devDependencies": { "@example/root-tool": "1.0.0" } }\n',
          ".lintrc.json": '{ "extends": ["@example/standard"] }\n',
          "shared.config.mjs":
            'export default { tools: ["@example/root-tool", "@example/shared"] };\n',
          "app/package.json":
            '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "scripts": { "lint": "stylelint --config lint-html.json", "check": "eslint -c check.js", "fmt": "prettier --config=fmt.json", "share": "vite build -c ../shared.config.mjs" }, "devDependencies": { "@example/standard": "1.0.0", "@example/html": "1.0.0", "@example/checker": "1.0.0", "@example/fmt": "1.0.0", "@example/shared": "1.0.0", "@example/unused": "1.0.0" } }\n',
          "app/src/main.ts": "export const main = 1;\n",
          "app/tsconfig.json": TSCONFIG,
          "app/lint-html.json":
            '{ "customSyntax": "@example/html", "extends": "../.lintrc.json" }\n',
          "app/check.js": 'export default { plugin: "@example/checker" };\n',
          "app/fmt.json": '{ "plugins": ["@example/fmt"] }\n',
        },
        ".",
      ),
    ).toEqual(["@example/unused"]);
  });

  it("is a module the program holds read against the manifest whose script names it, wherever it sits", () => {
    expect(
      unusedIn(
        {
          "package.json":
            '{ "name": "@example/app", "type": "module", "scripts": { "lint": "stylelint -c config/lint.ts", "top": "stylelint -c top.ts" }, "devDependencies": { "@example/plugin": "1.0.0", "@example/top": "1.0.0", "@example/unused": "1.0.0" } }\n',
          "tsconfig.json": TSCONFIG.replace("src/**/*.ts", "**/*.ts"),
          "config/lint.ts": 'export default { plugin: "@example/plugin" };\n',
          "top.ts": 'export default { plugin: "@example/top" };\n',
        },
        ".",
      ),
    ).toEqual(["@example/unused"]);
  });

  it("is one shell word however it is quoted, and is a JSON file or a module below the target root", () => {
    expect(
      unusedIn(
        {
          ".lintrc.json": '{ "extends": ["@example/above"] }\n',
          "app/package.json":
            '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "scripts": { "quoted": "stylelint --config \\"lint html.json\\"", "escaped": "stylelint -c lint\\\\ css.json", "single": "stylelint --config=\'lint md.json\'", "yaml": "stylelint -c lint.yml", "computed": "stylelint --config $CONFIG lint-env.json" }, "devDependencies": { "@example/html": "1.0.0", "@example/css": "1.0.0", "@example/md": "1.0.0", "@example/yaml": "1.0.0", "@example/env": "1.0.0", "@example/above": "1.0.0" } }\n',
          "app/src/main.ts": "export const main = 1;\n",
          "app/tsconfig.json": TSCONFIG,
          "app/lint html.json":
            '{ "customSyntax": "@example/html", "extends": "../.lintrc.json" }\n',
          "app/lint css.json": '{ "customSyntax": "@example/css" }\n',
          "app/lint md.json": '{ "customSyntax": "@example/md" }\n',
          "app/lint.yml": 'customSyntax: "@example/yaml"\n',
          "app/lint-env.json": '{ "customSyntax": "@example/env" }\n',
        },
        "app",
      ).sort(),
    ).toEqual(["@example/above", "@example/env", "@example/yaml"]);
  });

  it("is never a file in node_modules, nor is a JSON file a configuration file's string names there", () => {
    expect(
      unusedIn(
        {
          "package.json":
            '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "scripts": { "json": "stylelint -c node_modules/@example/preset/lint.json", "module": "stylelint --config node_modules/@example/preset/lint.config.mjs" }, "devDependencies": { "@example/preset": "1.0.0", "@example/schema": "1.0.0", "@example/json": "1.0.0", "@example/module": "1.0.0" } }\n',
          "src/main.ts": "export const main = 1;\n",
          "tsconfig.json": TSCONFIG,
          ".oxlintrc.json":
            '{ "$schema": "./node_modules/oxlint/configuration_schema.json", "plugins": ["@example/preset"] }\n',
          "node_modules/oxlint/configuration_schema.json": '{ "examples": ["@example/schema"] }\n',
          "node_modules/@example/preset/lint.json": '{ "customSyntax": "@example/json" }\n',
          "node_modules/@example/preset/lint.config.mjs":
            'export default { plugin: "@example/module" };\n',
        },
        ".",
      ).sort(),
    ).toEqual(["@example/json", "@example/module", "@example/schema"]);
  });

  it("is npx's -c value too, and is named by nodemon's command as by a script", () => {
    expect(
      unusedIn(
        {
          "package.json":
            '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "scripts": { "call": "npx -c ./settings.json" }, "nodemonConfig": { "exec": "stylelint -c watch.json" }, "devDependencies": { "@example/incidental": "1.0.0", "@example/watched": "1.0.0" } }\n',
          "src/main.ts": "export const main = 1;\n",
          "tsconfig.json": TSCONFIG,
          "settings.json": '{ "plugins": ["@example/incidental"] }\n',
          "watch.json": '{ "plugins": ["@example/watched"] }\n',
        },
        ".",
      ),
    ).toEqual([]);
  });

  it("is named by the program a launcher hands its words to, and by no option its program's row does not name a configuration by", () => {
    expect(
      unusedIn(
        {
          "package.json":
            '{ "name": "@example/app", "type": "module", "main": "./src/main.ts", "scripts": { "test:ci": "npx jest -c jest.ci.js", "gen": "tsx scripts/gen.ts --config gen.json", "lint": "npm run check -- -c lint.json", "check": "check .", "unknown": "lint --config unknown.json", "format": "prettier -c format.json ." }, "devDependencies": { "jest": "1.0.0", "ts-jest": "1.0.0", "@example/gen": "1.0.0", "@example/lint": "1.0.0", "@example/unknown": "1.0.0", "@example/format": "1.0.0", "@example/unused": "1.0.0" } }\n',
          "src/main.ts": "export const main = 1;\n",
          "tsconfig.json": TSCONFIG,
          "jest.ci.js": 'module.exports = { preset: "ts-jest" };\n',
          "node_modules/jest/package.json": '{ "name": "jest", "version": "1.0.0" }\n',
          "gen.json": '{ "plugins": ["@example/gen"] }\n',
          "lint.json": '{ "plugins": ["@example/lint"] }\n',
          "unknown.json": '{ "plugins": ["@example/unknown"] }\n',
          "format.json": '{ "plugins": ["@example/format"] }\n',
        },
        ".",
      ).sort(),
    ).toEqual([
      "@example/format",
      "@example/gen",
      "@example/lint",
      "@example/unknown",
      "@example/unused",
    ]);
  });

  it("is not read across a comment, an operator or an expansion, and a quoted or escaped # is literal", () => {
    const scripts = {
      commented: "stylelint . # --config commented.json",
      afterComment: "stylelint . # a note\nstylelint -c after.json",
      inWord: "stylelint --config lint#word.json",
      quoted: "stylelint --config '#quoted.json'",
      escaped: "stylelint --config \\#escaped.json",
      boundary: "stylelint --config < boundary.json",
      continued: "stylelint --config \\\ncontinued.json",
      doubleQuoted: 'stylelint --config "dq\\"name.json"',
      expanded: 'stylelint --config "\\\\$HOME.json"',
      tilde: "stylelint -c ~/tilde.json",
    };
    const dependencies = [
      "commented",
      "after",
      "word",
      "quoted",
      "escaped",
      "boundary",
      "continued",
      "dq",
      "home",
      "tilde",
    ];
    const lint = (name: string): string => `{ "customSyntax": "@example/${name}" }\n`;
    expect(
      unusedIn(
        {
          "app/package.json": `${JSON.stringify({
            name: "@example/app",
            type: "module",
            main: "./src/main.ts",
            scripts,
            devDependencies: Object.fromEntries(
              dependencies.map((one) => [`@example/${one}`, "1.0.0"]),
            ),
          })}\n`,
          "app/src/main.ts": "export const main = 1;\n",
          "app/tsconfig.json": TSCONFIG,
          "app/commented.json": lint("commented"),
          "app/after.json": lint("after"),
          "app/lint#word.json": lint("word"),
          "app/#quoted.json": lint("quoted"),
          "app/#escaped.json": lint("escaped"),
          "app/boundary.json": lint("boundary"),
          "app/continued.json": lint("continued"),
          'app/dq"name.json': lint("dq"),
          "app/\\$HOME.json": lint("home"),
          "app/~/tilde.json": lint("tilde"),
        },
        "app",
      ).sort(),
    ).toEqual(["@example/boundary", "@example/commented", "@example/home", "@example/tilde"]);
  });
});

// The cases above isolate their rule from serialization-contract; this one runs the
// default configuration, the class on, over this family's own shape: the open retention
// removes only the findings of data members it holds back and adds none.
describe("the open retention under the default configuration", () => {
  it("removes only data-member findings, and adds none, over a file no entry reaches beside an entry's member", () => {
    expect(
      openFiltered({
        "main.ts": "class E { spare = 1; }\nconsole.log(new E());\n",
        "orphan.ts": "export class Orphan { field = 1; }\n",
      }),
    ).toEqual({ removed: ["DS1003 E.spare"], added: [] });
  }, 60_000);
});
