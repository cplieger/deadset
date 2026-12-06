export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

function fail(value: never): string {
  return JSON.stringify(value);
}

out.push(fail(new Sent() as never));
