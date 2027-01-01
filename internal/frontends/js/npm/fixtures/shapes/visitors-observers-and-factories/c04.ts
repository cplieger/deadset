import { ran } from "./ran.ts";
// a local class handed out as an interface; a unit of work begun by a factory
interface Tx04 { commit(): Promise<void>; rollback(): Promise<void> }
function begin04(): Tx04 { class PgTx04 { async commit(): Promise<void> { ran("PgTx04.commit"); } async rollback(): Promise<void> { ran("PgTx04.rollback"); } } return new PgTx04(); }
class Mem04 { async commit(): Promise<void> { ran("Mem04.commit"); } async rollback(): Promise<void> { ran("Mem04.rollback"); } }
async function tx04<T>(open: () => Tx04 | Promise<Tx04>, f: () => T): Promise<T> { const t = await open(); try { const r = f(); await t.commit(); return r; } catch (e) { await t.rollback(); throw e; } }
export async function run(): Promise<void> { await tx04(begin04, () => 1); await tx04(async () => new Mem04(), () => 1); await tx04(begin04, () => { throw new Error("a"); }).catch(() => 0); await tx04(() => new Mem04(), () => { throw new Error("a"); }).catch(() => 0); }
