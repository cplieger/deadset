import { ran } from "./ran.ts";
// a retry policy picked by a function with defaults in the pattern
interface Policy06 { delay(n: number): number }
class Fixed06 { delay(n: number): number { ran("Fixed06.delay"); return n; } }
class Expo06 { delay(n: number): number { ran("Expo06.delay"); return n * n; } }
function retry06({ policy = new Fixed06(), times = 1 }: { policy?: Policy06; times?: number } = {}): number { return policy.delay(times); }
export function run(): void { retry06(); const o = { policy: new Expo06() }; retry06(o); }
