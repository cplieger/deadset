import { ran } from "./ran.ts";
// toJSON of a member of a class handed to fetch's body through a helper of rest arguments
class When12 { readonly n = 1; toJSON() { return ran("When12.toJSON"); } }
class Http12 { readonly sent: string[] = []; request(method: string, init: { body?: string }): void { this.sent.push(method + (init.body ?? "")); } post<B>(url: string, body: B): void { this.request("POST" + url, { body: JSON.stringify({ data: body }) }); } }
export function run(): void { const p = { at: new When12() }; new Http12().post("/a", p); }
