// helper is called by the class the second box holds.
function helper(): string {
  return "live";
}

class Payload {
  toJSON(): string {
    return helper();
  }
}

type Cases = {
  plain: string;
  live: Payload;
};

interface Box<K extends keyof Cases = "plain"> {
  value: Cases[K];
}

declare const boxes: { first: Box; second: Box<"live"> };

console.log(JSON.stringify(boxes), boxes.first.value, new Payload() !== undefined);
