// Lost is stored where its type is no longer known, and nobody can tell who reads it there.
class Lost {
  toJSON(): string {
    return "lost";
  }
}

// Held is stored under its own type.
class Held {
  toJSON(): string {
    return "held";
  }
}

const anything: { value: unknown } = { value: 0 };
const known: { value: Held | undefined } = { value: undefined };

anything.value = new Lost();
known.value = new Held();
console.log(anything.value === undefined, known.value === undefined);
