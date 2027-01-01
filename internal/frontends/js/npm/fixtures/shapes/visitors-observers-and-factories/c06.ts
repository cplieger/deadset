import { ran } from "./ran.ts";
// a hook called through a class whose own shape is optional
abstract class Task06 { protected abstract run(): void; onDone?(): void; start(): void { this.run(); this.onDone?.(); } }
class Mail06 extends Task06 { protected run(): void { ran("Mail06.run"); } override onDone(): void { ran("Mail06.onDone"); } }
export function run(): void { new Mail06().start(); }
