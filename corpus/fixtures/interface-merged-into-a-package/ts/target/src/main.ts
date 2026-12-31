import { run } from "kit";

declare module "kit" {
  interface Options {
    readonly retries?: number;
  }
  interface Register {
    readonly router: string;
  }
  interface Fresh {
    readonly unused: true;
  }
}

run();
