import { send } from "./outside.js";

class Sent {
  first = 1;
  second = 2;
}

export const sent = send(new Sent());
