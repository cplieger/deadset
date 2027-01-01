import { ran } from "./ran.ts";
// providers with useClass, made inside
interface Mailer02 { send(to: string): void }
interface Provider02 { readonly token: symbol; readonly useClass: new () => unknown }
const MAILER = Symbol("mailer");
class SmtpMailer02 { send(to: string): void { ran("SmtpMailer02.send"); void to; } }
const providers02: Provider02[] = [{ token: MAILER, useClass: SmtpMailer02 }];
function resolve02<T>(token: symbol): T { const p = providers02.find((x) => x.token === token); if (p === undefined) { throw new Error("no"); } return new p.useClass() as T; }
export function run(): void { resolve02<Mailer02>(MAILER).send("a"); }
