import { ran } from "./ran.ts";
// destructured options and methods
class Repo02 { find(id) { ran("Repo02.find"); return id; } save(x) { ran("Repo02.save"); return x; } }
function service02({ repo }) { return { get: (id) => repo.find(id), put(x) { return repo.save(x); } }; }
export function run() { const s = service02({ repo: new Repo02() }); s.get(1); s.put(2); }
