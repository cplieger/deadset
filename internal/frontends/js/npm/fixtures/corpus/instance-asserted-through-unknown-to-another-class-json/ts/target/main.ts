export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

function identity<T>(value: T): T {
  return value;
}

class Claimed {
  claimed = 3;
}

export const claimed = new Claimed().claimed;
out.push(JSON.stringify(identity(new Sent() as unknown as Claimed)));
