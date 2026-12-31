export async function send(o) { return JSON.stringify(o.body ?? o.json); }
export class Reply extends Response { static json(b, i) { return Response.json(b, i); } }
export const ctx = { json: (o, s) => new Response(JSON.stringify(o), { status: s ?? 200 }) };
export function data(v) { return { body: JSON.stringify(v) }; }
export function label(x) { return `${x}`; }
export class Table { constructor(o) { this.rows = o.rows; } print() { return this.rows.map((r) => Object.values(r).map(String).join("|")).join("\n"); } }
export function chart(o) { return JSON.stringify(o); }
