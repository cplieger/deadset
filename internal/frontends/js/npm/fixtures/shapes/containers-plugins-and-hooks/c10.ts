import { ran } from "./ran.ts";
// the same with a checked key
class Api10 { ping(): string { return ran("Api10.ping"); } pong(): string { return ran("Api10.pong"); } }
function call10(api: Api10, method: string): unknown { return Object.hasOwn(Api10.prototype, method) ? api[method as keyof Api10]() : undefined; }
export function run(): void { call10(new Api10(), "ping"); call10(new Api10(), "pong"); }
