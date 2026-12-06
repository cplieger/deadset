import { env, stop } from "./sound.js";
import { FakeContext } from "./fake.js";

env.ctor = FakeContext;
stop();
