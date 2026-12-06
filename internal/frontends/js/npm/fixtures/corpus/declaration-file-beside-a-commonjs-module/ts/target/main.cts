import views = require("./views.cjs");

import type { Used } from "./types.js";
import type { Shape } from "./other.js";

const used: Used = { a: views.view() };
const shape: Shape = { b: used.a };
console.log(shape.b);
