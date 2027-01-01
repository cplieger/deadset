import { Module, register, type Factory, type Options } from "mong";
import { shared } from "./shared.ts";
import { sampled } from "./sampled.ts";

class Config implements Factory {
  create(): Options {
    return { uri: shared() + sampled() };
  }

  spare(): void {}
}

@Module({ imports: [register({ useClass: Config })] })
export class Sample {}
