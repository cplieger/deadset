import { View } from "./components.js";

class Payload {
  wire = 1;
}

const value: object = new Payload();
export const shown = <View data={value} />;
