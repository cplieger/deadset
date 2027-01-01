import { ran } from "./ran.ts";
// a command line whose words are methods
class Cli07 { build() { ran("Cli07.build"); } deploy() { ran("Cli07.deploy"); } exec(argv) { const cmd = argv[0]; if (typeof this[cmd] === "function") { this[cmd](); } } }
export function run() { new Cli07().exec(["build"]); new Cli07().exec(["deploy"]); }
