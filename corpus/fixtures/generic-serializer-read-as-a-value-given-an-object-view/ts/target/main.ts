export const out: string[] = [];

function save<T>(value: T): string {
  return JSON.stringify(value);
}

class Sent {
  first = 1;
  second = 2;
}

const saver = { save };
out.push(saver.save(new Sent() as object));
