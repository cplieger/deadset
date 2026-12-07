export const out: string[] = [];

function identity<T>(value: T): T {
  return value;
}

class Asserted {
  first = 1;
  second = 2;
}

out.push(JSON.stringify(identity(new Asserted() as object)));

class Direct {
  first = 1;
  second = 2;
}

out.push(JSON.stringify(new Direct()));
