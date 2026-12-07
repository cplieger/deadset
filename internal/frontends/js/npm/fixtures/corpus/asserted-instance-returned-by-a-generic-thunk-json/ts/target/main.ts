export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

function run<T>(make: () => T): T {
  return make();
}

out.push(JSON.stringify(run(() => new Sent() as object)));
