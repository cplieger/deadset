export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

const hidden = new Sent() as never;
out.push(JSON.stringify(hidden));
