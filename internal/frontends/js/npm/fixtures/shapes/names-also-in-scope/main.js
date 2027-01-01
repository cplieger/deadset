class Repo { user(id) { console.log("RAN Repo.user"); return id; } count() { console.log("RAN Repo.count"); return 1; } }
function load(repo) { const user = repo.user(1); const n = repo.count(); return [user, n]; }
load(new Repo());
function count2() { return 1; }
function render(x) { return x.count2; }
render({});
