import { ran } from "./ran.ts";
// destructured in the parameter
class Ctx04 { render(x) { ran("Ctx04.render"); return x; } }
function page04({ render }) { return render("a"); }
export function run() { page04(new Ctx04()); }
