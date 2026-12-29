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

// later is called by the class the second of two aliases alike may hold.
function later(): string {
  return "later";
}

class Later {
  toJSON(): string {
    return later();
  }
}

type Plain<T> = T extends string ? string : number;
type Live<T> = T extends string ? Later : number;

export function send<T>(value: { plain: Plain<T>; live: Live<T> }): string {
  return JSON.stringify(value);
}

console.log(send<number>({ plain: 1, live: 2 }), new Later() !== undefined);

// mapped is called by the class a box holds for one of two mapped types alike.
function mapped(): string {
  return "mapped";
}

class Mapped {
  toJSON(): string {
    return mapped();
  }
}

interface Source<T> {
  tag: { [K in "kind"]: T };
}

interface Tagged<K, U> {
  marker?: U;
  value: K extends { kind: "live" } ? Mapped : string;
}

export function tagged<U>(value: {
  first: Tagged<Source<"plain">["tag"], U>;
  second: Tagged<Source<"live">["tag"], U>;
}): string {
  return JSON.stringify(value) + String(value.first.value) + String(value.first.marker);
}

console.log(tagged<number>({ first: { value: "a" }, second: { value: new Mapped() } }));

// parsed is called by the class a box of one of two string patterns holds.
function parsed(): string {
  return "parsed";
}

class Parsed {
  toJSON(): string {
    return parsed();
  }
}

interface Entry<K> {
  value?: K extends `json:${string}` ? Parsed : string;
}

const batch: {
  raw: Entry<`text:${string}`>;
  read: { item: Entry<`json:${string}`> };
} = { raw: { value: "ready" }, read: { item: {} } };

batch.read.item.value = new Parsed();
console.log(JSON.stringify(batch));
