import { ran } from "./ran.ts";
import { Base02 } from "./base02.ts";
export default class extends Base02 { protected hook(): void { ran("child02.hook"); } }
