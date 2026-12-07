class Hidden {
  first = 1;
  second = 2;
}

export function make(): object {
  return new Hidden();
}

export function save<T>(value: T): string {
  return JSON.stringify(value);
}
