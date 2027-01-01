import { ran } from "./ran.ts";
// a remote call dispatched by the request's method
class Api09 { ping(): string { return ran("Api09.ping"); } }
function call09(api: Api09, method: string): unknown { return (api as any)[method](); }
export function run(): void { call09(new Api09(), "ping"); }
