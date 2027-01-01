import { ran } from "./ran.ts";
// an unnamed default class that extends one of the program
import Child02 from "./kid02.ts";
import { Base02 } from "./base02.ts";
function go02(b: Base02): void { b.start(); }
export function run(): void { go02(new Child02()); }
