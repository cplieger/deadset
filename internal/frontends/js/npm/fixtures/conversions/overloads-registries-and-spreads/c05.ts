import { ran } from "./ran.ts";
// function type with a member given by an object of functions
interface P05 { readonly n: number }
interface Api05 { load(): Promise<P05> }
class M05 { readonly n = 1; toString() { return ran("M05"); } }
const api05: Api05 = { async load() { return new M05(); } };
export async function run(): Promise<string> { return `${await api05.load()}`; }
