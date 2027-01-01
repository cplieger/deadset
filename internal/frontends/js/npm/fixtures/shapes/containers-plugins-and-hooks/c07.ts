import { ran } from "./ran.ts";
// static overrides called through this and through this.constructor
class Model07 { static table(): string { return "none"; } static describe(): string { return this.table(); } name(): string { return (this.constructor as typeof Model07).label(); } static label(): string { return "model"; } }
class User07 extends Model07 { static override table(): string { return ran("User07.table"); } static override label(): string { return ran("User07.label"); } }
export function run(): void { User07.describe(); new User07().name(); }
