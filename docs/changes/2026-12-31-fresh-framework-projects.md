# A fresh project of each framework shows no false finding

A project that a generator such as `create-next-app` or `create-nuxt` has just written uses nearly all of its code and packages. deadset still reported some of it as unused, often with certainty: 40 findings in a new Nuxt project, for example. It now reports only what nothing uses.

## What is different

### Code

- An interface in `declare module "a-package" { ... }` is in use when it extends an interface of the package. `Register` of TanStack Router and `Future` of Remix are examples.
- A component is in use when the markup of another component names it and a generated `components.d.ts` lists it, as Nuxt and `unplugin-vue-components` write one. The same is true of a function that only markup calls and that such a file declares as a global.
- deadset reports nothing about a file in `node_modules`, even if a `tsconfig.json` names the file by its path.
- A generated file that declares nothing is no finding.
- A file is a `possible` finding when a shell script, a task runner's file, a `Dockerfile` or a page such as the README has a line that runs it, such as `node scripts/build.ts`.

### Packages

- A stylesheet uses the package it names in `@import`, `@use`, `@forward`, `@plugin` or `@reference`. The style block of a component and the scripts of an HTML file count too.
- A path that starts with `node_modules/` in a `tsconfig.json`, a stylesheet or an HTML file uses the package.
- The `overrides` of an `.eslintrc` file name plugins and configurations by their short names.
- A package is a `possible` finding when its framework or tool loads it without being told. deadset knows this for Astro (`sharp`), Nuxt (`typescript`, `vue-tsc` and icon sets), React Router and Remix (`isbot` and their `node` package), Qwik City (`undici`), mitata, native Expo modules, `typescript` beside a `tsconfig.json`, `@types/node`, and the types of a package that has none of its own.

## What to change

- Remove suppressions of such findings. deadset names each one as stale.
- Read contract version 8.19.0 where you compare it.
