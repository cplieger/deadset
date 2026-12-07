export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

out.push(JSON.stringify(Array.of(new Sent() as object)[0]));
