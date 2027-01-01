import { ran } from "./ran.ts";
// an async queue of plain JavaScript
class Queue07 { constructor() { this.jobs = []; this.done = Promise.resolve(); } add(job) { this.jobs.push(job); this.done = this.done.then(() => this.next()); return this.done; } async next() { ran("Queue07.next"); const j = this.jobs.shift(); if (j) { await j.perform(); } } }
class Resize07 { async perform() { ran("Resize07.perform"); } }
export async function run() { await new Queue07().add(new Resize07()); }
