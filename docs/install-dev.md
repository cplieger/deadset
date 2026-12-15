# Installing a dev tag

The last published set stays the supported install until potence v1.0.0-dev.1: deadset v2.0.0-dev.59 with deadset-go v2.0.0-dev.66 and deadset-ts 8.0.0-dev.34, installed as the [README](../README.md#install) shows.

A dev tag that carries this page is one pair: the `deadset` host, which analyzes Go and Protocol Buffers itself, and the JavaScript and TypeScript worker `deadset-ts`, which the host starts for a JavaScript or TypeScript target. The host runs only a worker of its own build: at start the worker names its build, and a host paired with any other build ends the run with exit code 3 and `run failure: frontend-version`, naming both builds. Nothing publishes `@cplieger/deadset-ts` from this repository, so the worker of a dev tag is packed from the same tag.

## Install

Set `tag` to the dev tag, then build the worker from a clone of the tag, install it, and install the host of the same tag:

```sh
tag=v2.0.0-dev.67 # the dev tag to install
git clone --depth 1 --branch "$tag" https://github.com/cplieger/deadset.git deadset-src
cd deadset-src/internal/frontends/js/npm
npm ci
npm version --no-git-tag-version "${tag#v}"
npm pack
npm install --global --ignore-scripts "cplieger-deadset-ts-${tag#v}.tgz"
cd -
go install "github.com/cplieger/deadset/v2/cmd/deadset@$tag"
```

`npm pack` writes the version into the package as the worker's build, and `go install` of the tag stamps the same version on the host. The host of a target with no JavaScript or TypeScript never starts the worker, so it runs without one.

## Check the pair

```sh
deadset version
cat "$(npm root --global)/@cplieger/deadset-ts/src/build-id.json"
```

The first prints `deadset` and the tag without its `v`, and the second the build the worker names, `{"build":"<the tag without its v>"}`. A run on a JavaScript or TypeScript target that ends with `frontend-version` means the two were built from different tags: install both again from one tag.
