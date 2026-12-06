export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

class Holder<T> {
  constructor(private readonly held: T) {}
  get(): T {
    return this.held;
  }
}

out.push(JSON.stringify(new Holder(new Sent() as object).get()));
