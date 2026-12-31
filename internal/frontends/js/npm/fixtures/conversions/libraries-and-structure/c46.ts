import { ran } from "./ran.ts";
// namespace import and default export
import * as ns from "./m46.ts";
import Cash, { type P46 } from "./m46.ts";
function show46(p: P46): string { return `${p}`; }
export function run(): string { return show46(new ns.Coin46()) + show46(new Cash()); }
