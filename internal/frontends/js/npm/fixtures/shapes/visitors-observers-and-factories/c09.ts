import { ran } from "./ran.ts";
// polymorphic static creation, and a method only the subclass has
class Model09 { static create<T extends Model09>(this: new () => T): T { return new this(); } save(): void { this.hook(); } protected hook(): void {} }
class Post09 extends Model09 { publish(): void { ran("Post09.publish"); this.save(); } protected override hook(): void { ran("Post09.hook"); } }
export function run(): void { Post09.create().publish(); }
