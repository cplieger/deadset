import { ran } from "./ran.ts";
// a static create of plain JavaScript and a method of the subclass alone
class Model01 { static create(o) { return Object.assign(new this(), o); } save() { return this; } }
class User01 extends Model01 { greet() { ran("User01.greet"); } }
export function run() { User01.create({ a: 1 }).save().greet(); User01.create({}).greet(); }
