import { extend } from "./extended.js";
import { shaped } from "./helper.js";
import type { Marks } from "./loaded.js";
import { limit, type Frames } from "./recorded.js";

const frames = JSON.parse('{"count": 1}') as Frames;
if (frames.count > limit || (JSON.parse('{"count": 1}') as Marks).count > 1) {
  throw new Error("too many frames");
}
shaped('{"count": 1}');
extend(["frames"]);
