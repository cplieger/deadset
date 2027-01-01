import { ran } from "./ran.ts";
// the object of a request, extended by each step
class Session10 { touch() { ran("Session10.touch"); } }
const steps10 = [(req, next) => { req.session = new Session10(); next(); }, (req, next) => { req.session.touch(); next(); }];
export function run() { const req = {}; const go = (i) => { const s = steps10[i]; if (s) { s(req, () => go(i + 1)); } }; go(0); }
