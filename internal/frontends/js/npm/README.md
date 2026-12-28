# deadset-ts

deadset-ts is the TypeScript and JavaScript front end of [deadset](https://github.com/cplieger/deadset). The `deadset` command runs it as a worker process: deadset-ts reads your `tsconfig.json` and `jsconfig.json` projects, a JavaScript package with neither, and Vue, Svelte and Astro scripts, with the type information of TypeScript 7.1.0-dev.20261130.1, its one dependency, and sends deadset the declarations and references it found. deadset decides what is dead and writes the report.

The package has no commands for users and no library API. Install it beside the `deadset` host it was packed with: a worker from another build is refused, and the error names the install command. [Installing a dev tag](https://github.com/cplieger/deadset/blob/dev/docs/install-dev.md) gives the commands. It needs Node.js 24.11 or later and is licensed under GPL-3.0-or-later.

## Documentation

- [Configuration](docs/configuration.md) lists every setting the front end reads, the suppression files and the scope document.
- [How deadset-ts works](docs/how-it-works.md) explains the projects it loads, the roots it starts from and what it holds back.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Disclaimer

This project is built with care and follows security best practices, but it is intended for personal / self-hosted use. No guarantees of fitness for production environments. Use at your own risk.

This project was built with AI assistance. The human maintainer defines architecture, supervises implementation, and makes all final decisions.

## License

GPL-3.0-or-later. See [LICENSE](LICENSE).

Third-party attributions are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
