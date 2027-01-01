import { ran } from "./ran.ts";
// a class seen as the interface of what it wraps
interface Reader12 { read(): string | undefined }
class Text12 { #n = 0; read(): string | undefined { ran("Text12.read"); this.#n += 1; return this.#n > 1 ? undefined : "a"; } }
class Upper12 { readonly #r: Reader12; constructor(r: Reader12) { this.#r = r; } read(): string | undefined { ran("Upper12.read"); return this.#r.read()?.toUpperCase(); } }
function* lines12(r: Reader12): Generator<string> { for (let s = r.read(); s !== undefined; s = r.read()) { yield s; } }
export function run(): void { [...lines12([Upper12].reduce<Reader12>((r, C) => new C(r), new Text12()))]; }
