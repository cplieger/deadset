class Counter {
  used = 1;
  unused = 2;
}

function twice(value: number): number {
  return value * 2;
}

export const total = twice(new Counter().used);
