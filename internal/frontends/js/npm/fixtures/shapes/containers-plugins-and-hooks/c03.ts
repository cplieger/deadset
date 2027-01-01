import { ran } from "./ran.ts";
// an optional hook a base class's own call reaches
interface Widget03 { readonly id: string; onInit?(): void }
function start03(w: Widget03): void { w.onInit?.(); }
abstract class Component03 { readonly id = "x"; mount(): void { start03(this); } }
class Clock03 extends Component03 { onInit(): void { ran("Clock03.onInit"); } }
export function run(): void { new Clock03().mount(); }
