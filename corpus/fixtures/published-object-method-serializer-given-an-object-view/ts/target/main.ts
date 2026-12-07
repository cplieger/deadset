class Sent {
  first = 1;
  second = 2;
}

export function make(): object {
  return new Sent();
}

export const api = {
  save<T>(value: T): string {
    return JSON.stringify(value);
  },
};
