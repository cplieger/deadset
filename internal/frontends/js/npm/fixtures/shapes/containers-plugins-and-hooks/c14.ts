import { ran } from "./ran.ts";
// a registry of classes by name, made by key
interface Exporter14 { export(): string }
class Csv14 { export(): string { return ran("Csv14.export"); } }
class Pdf14 { export(): string { return ran("Pdf14.export"); } }
const registry14: Record<string, new () => Exporter14> = { csv: Csv14, pdf: Pdf14 };
export function run(): void { for (const k of ["csv", "pdf"]) { const C = registry14[k]; if (C !== undefined) { new C().export(); } } }
