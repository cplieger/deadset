// The version decides which plugin is loaded.
const version = process.argv.length;
export const plugin: unknown = await import(`plugin-${String(version)}`);
declare const process: { readonly argv: readonly string[] };

// Written into a file that another program runs.
console.log(`import { kit } from "runtime-kit";`);
