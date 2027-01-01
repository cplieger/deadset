import { ran } from "./ran.ts";
// options copied into the object
class Repo03 { find(id) { ran("Repo03.find"); return id; } }
class Service03 { constructor(opts = {}) { Object.assign(this, opts); } get(id) { return this.repo.find(id); } }
export function run() { new Service03({ repo: new Repo03() }).get(1); }
