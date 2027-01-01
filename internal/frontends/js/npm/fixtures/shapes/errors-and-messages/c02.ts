import { ran } from "./ran.ts";
// errors with a method of their own, read from a caught value
class HttpError02 extends Error { readonly status = 500; toResponse(): string { return ran("HttpError02.toResponse"); } unused(): string { return "never"; } }
interface Responds02 { toResponse(): string }
const responds02 = (e: unknown): e is Responds02 => typeof (e as Partial<Responds02>)?.toResponse === "function";
export function run(): string { try { throw new HttpError02("a"); } catch (e) { return responds02(e) ? e.toResponse() : ""; } }
