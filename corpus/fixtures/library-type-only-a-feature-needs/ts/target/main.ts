export {};

declare global {
  interface SymbolConstructor {
    readonly asyncDispose: unique symbol;
  }
}

class Lease {
  async [Symbol.asyncDispose](): Promise<void> {
    await Promise.resolve();
  }

  extend(): void {
    throw new Error("nothing extends a lease");
  }
}

await using lease = new Lease();
void lease;
