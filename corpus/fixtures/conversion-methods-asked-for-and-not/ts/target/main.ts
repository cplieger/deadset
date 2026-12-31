// Sent is written by JSON.stringify inside a list, and never made into text.
class Sent {
  readonly at: number;

  constructor(at: number) {
    this.at = at;
  }

  toJSON(): number {
    return this.at;
  }

  toString(): string {
    return `sent at ${this.at}`;
  }
}

// Shown is put into a template, and never serialized.
class Shown {
  readonly title: string;

  constructor(title: string) {
    this.title = title;
  }

  toJSON(): string {
    return this.title;
  }

  toString(): string {
    return this.title;
  }
}

// Added stands beside a string and a number, so its primitive value is asked for.
class Added {
  readonly amount: number;

  constructor(amount: number) {
    this.amount = amount;
  }

  valueOf(): number {
    return this.amount;
  }

  toLocaleString(): string {
    return "an amount";
  }
}

// Kept is only stored and counted: nobody converts it.
class Kept {
  readonly size = 1;

  toJSON(): number {
    return this.size;
  }

  toString(): string {
    return "kept";
  }
}

// Handed goes to a function of the program that takes anything and serializes it.
class Handed {
  readonly name: string;

  constructor(name: string) {
    this.name = name;
  }

  toJSON(): string {
    return this.name;
  }

  toString(): string {
    return this.name;
  }
}

// Idle is serialized only by a function nobody calls.
class Idle {
  readonly size = 1;

  toJSON(): number {
    return this.size;
  }
}

function never(): string {
  return JSON.stringify(new Idle());
}

function write(value: unknown): string {
  return JSON.stringify({ value });
}

const kept: Kept[] = [new Kept()];

console.log(JSON.stringify([new Sent(1)]));
console.log(`${new Shown("title")}`);
console.log(+new Added(2) + 1);
console.log(kept.map((one) => one.size).length);
console.log(write(new Handed("name")));
console.log(new Idle().size);
