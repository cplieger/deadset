export const c = { json: (o, s) => new Response(JSON.stringify(o), { status: s ?? 200 }) };
export class NextResponse extends Response { static json(b, i) { return Response.json(b, i); } }
export function debounce(fn) { return fn; }
export function sortBy(xs, key) { return [...xs].sort((a, b) => ((key ? key(a) : a) < (key ? key(b) : b) ? -1 : 1)); }
export function template(t) { return (d) => t.replace(/\$\{(\w+)\}/g, (_, k) => `${d[k]}`); }
export class Queue { async add(n, data) { JSON.stringify(data); return { data }; } }
export const logger = { info(m, meta) { JSON.stringify(meta); }, child(b) { JSON.stringify(b); return logger; } };
export const http = { post: async (u, cfg) => { JSON.stringify(cfg.data); return ""; } };
export const app = { get(p, h) { this.last = JSON.stringify(h({}, {})); }, async route(o) { JSON.stringify(await o.handler()); } };
