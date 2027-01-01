import { ran } from "./ran.ts";
// plain JavaScript: a plugin host
class Host01 { constructor() { this.plugins = []; } use(p) { this.plugins.push(p); return this; } start() { for (const p of this.plugins) { p.setup(this); } } }
class Metrics01 { setup(host) { ran("Metrics01.setup"); void host; } teardown() { ran("Metrics01.teardown"); } }
export function run() { new Host01().use(new Metrics01()).start(); }
