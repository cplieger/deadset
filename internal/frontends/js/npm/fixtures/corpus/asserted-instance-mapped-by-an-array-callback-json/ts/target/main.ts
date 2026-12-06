export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

const mapped = [new Sent() as object].map((value) => value);
out.push(JSON.stringify(mapped[0]));
