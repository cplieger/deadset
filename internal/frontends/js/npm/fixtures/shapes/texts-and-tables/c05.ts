import { ran } from "./ran.ts";
// toJSON inside a response envelope of generics and a promise
class At05 { readonly t = 1; toJSON(): string { return ran("At05.toJSON"); } }
interface Env05<T> { readonly ok: boolean; readonly data?: T }
const ok05 = <T>(data: T): Env05<T> => ({ ok: true, data });
async function send05<T>(p: Promise<Env05<T>>, w: (s: string) => void): Promise<void> { w(JSON.stringify(await p)); }
async function load05() { return ok05({ at: new At05() }); }
export async function run(): Promise<void> { await send05(load05(), () => {}); }
