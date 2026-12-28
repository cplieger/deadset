import { limit, type Frames } from "./recorded.js";

const frames = JSON.parse('{"count": 1}') as Frames;
if (frames.count > limit) {
  throw new Error("too many frames");
}
