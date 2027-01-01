import { ran } from "./ran.ts";
// thrown errors with a helper nobody uses
class HttpError05 extends Error { readonly status = 500; toResponse(): string { return ran("HttpError05.toResponse"); } }
export function run(): number { try { throw new HttpError05("x"); } catch (e) { return e instanceof HttpError05 ? e.status : 0; } }
