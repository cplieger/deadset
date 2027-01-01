import { ran } from "./ran.ts";
// a type guard for a capability
interface Entity04 { readonly id: string }
interface Validatable04 { validate(): boolean }
function canValidate04(e: Entity04): e is Entity04 & Validatable04 { return "validate" in e; }
class User04 { readonly id = "u"; validate(): boolean { ran("User04.validate"); return true; } }
function check04(all: readonly Entity04[]): boolean { return all.every((e) => !canValidate04(e) || e.validate()); }
export function run(): void { check04([new User04()]); }
