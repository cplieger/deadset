class Sent {
  first = 1;
  second = 2;
}

export function make(): object {
  return new Sent();
}

export const save = <T,>(value: T): string => JSON.stringify(value);
