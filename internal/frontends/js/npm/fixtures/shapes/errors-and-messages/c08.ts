import { ran } from "./ran.ts";
// optional calls of an object under a condition type
interface Base08 { readonly id: string }
interface Dropable08 { drop(at: number): void }
class Card08 { readonly id = "c"; drop(at: number): void { ran("Card08.drop"); void at; } }
function as08<T>(b: Base08, name: keyof T & string): T | undefined { return name in b ? (b as unknown as T) : undefined; }
export function run(): void { const b: Base08 = new Card08(); as08<Dropable08>(b, "drop")?.drop(1); }
