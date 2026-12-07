export const out: string[] = [];

function identity<T>(value: T): T {
  return value;
}

class Viewed {
  first = 1;
  second = 2;
}

const view: {} = new Viewed();
out.push(JSON.stringify(identity(view)));
