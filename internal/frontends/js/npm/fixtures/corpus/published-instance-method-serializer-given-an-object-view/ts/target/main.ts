class Sent {
  first = 1;
  second = 2;
}

export function make(): object {
  return new Sent();
}

class Saver {
  save<T>(value: T): string {
    return JSON.stringify(value);
  }
}

export function saver(): Saver {
  return new Saver();
}
