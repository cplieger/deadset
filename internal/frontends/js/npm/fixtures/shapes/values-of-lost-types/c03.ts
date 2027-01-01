import { ran } from "./ran.ts";
// every service of an application, started through Object.values
class Db03 { start(): void { ran("Db03.start"); } }
class Http03 { start(): void { ran("Http03.start"); } }
class App03 { readonly db = new Db03(); readonly http = new Http03(); start(): void { for (const s of Object.values(this)) { s.start(); } } }
export function run(): void { new App03().start(); }
