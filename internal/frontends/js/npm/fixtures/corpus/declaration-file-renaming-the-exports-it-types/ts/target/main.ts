import view from "./views.mjs";
import { render } from "./views.mjs";
import Panels = require("./panels.cjs");

console.log(view(), render(), new Panels().show());
