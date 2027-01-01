import { Clock01, Notes01 } from "./c01.ts";
const seen: string[] = [];
class FakeStore { load(): string { seen.push("FakeStore.load"); return ""; } save(s: string): void { seen.push("FakeStore.save"); void s; } }
class FakeClock { now(): number { seen.push("FakeClock.now"); return 1; } reset(): void {} }
class StubClock extends Clock01 { override now(): number { seen.push("StubClock.now"); return 2; } }
new Notes01(new FakeStore(), new FakeClock() as unknown as Clock01).add("a");
new Notes01(new FakeStore(), new StubClock()).add("a");
const deps: any = { store: new FakeStore(), clock: Object.assign(new FakeClock(), { at: 1 }) };
new Notes01(deps.store, deps.clock).add("b");
console.log("RAN " + seen.join(","));
