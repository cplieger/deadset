import { ran } from "./ran.ts";
// one interface given to another by a function's parameter, and an interface that repeats a method
interface Closer08 { close(): void }
interface File08 extends Closer08 { close(): void; read(): string }
class Local08 { close(): void { ran("Local08.close"); } read(): string { return ran("Local08.read"); } }
const shut08 = (c: Closer08): void => { c.close(); };
function use08<T>(open: () => File08, f: (x: File08) => T): T { const x = open(); try { return f(x); } finally { shut08(x); } }
export function run(): void { use08(() => new Local08(), (x) => x.read()); }
