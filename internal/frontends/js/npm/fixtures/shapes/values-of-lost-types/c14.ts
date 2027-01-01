import { ran } from "./ran.ts";
// a loop over prototypes that binds each route
class Routes14 { index(): string { return ran("Routes14.index"); } show(): string { return ran("Routes14.show"); } }
function mount14(o: object): Map<string, () => unknown> { const m = new Map<string, () => unknown>(); for (const k of Object.getOwnPropertyNames(Object.getPrototypeOf(o))) { const f: unknown = Reflect.get(o, k); if (k !== "constructor" && typeof f === "function") { m.set(k, () => f.call(o)); } } return m; }
export function run(): void { const m = mount14(new Routes14()); m.get("index")?.(); m.get("show")?.(); }
