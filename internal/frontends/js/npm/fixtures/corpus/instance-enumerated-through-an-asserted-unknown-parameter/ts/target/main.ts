export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

function names(value: unknown): string {
  return Object.keys(value as object).join(",");
}

out.push(names(new Sent()));
