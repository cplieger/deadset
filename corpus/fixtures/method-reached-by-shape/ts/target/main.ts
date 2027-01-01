// Each class below is met only through a type it has the shape of; none names an interface.
interface Printed {
  print(): string;
}

// Literal: its parameter writes the type in place.
class Literal {
  print(): string {
    return "literal";
  }
}

function literal(x: { print(): string }): string {
  return x.print();
}

// Partly: the type is a mapped one.
class Partly {
  print(): string {
    return "partly";
  }
}

function partly(x: Partial<Printed>): string {
  return x.print?.() ?? "";
}

// Held: the value lies in an object that a variable holds.
class Held {
  print(): string {
    return "held";
  }
}

function held(x: { readonly total: Printed }): string {
  return x.total.print();
}

const holding = { total: new Held() };

// Listed: the value lies in a list that a variable holds.
class Listed {
  print(): string {
    return "listed";
  }
}

function listed(all: readonly Printed[]): string {
  return all.map((x) => x.print()).join();
}

const list = [new Listed()];

// Kept: the value is a field of another class.
class Kept {
  print(): string {
    return "kept";
  }
}

class Keeper {
  readonly kept = new Kept();
}

function keeper(x: { readonly kept: Printed }): string {
  return x.kept.print();
}

// Mapped: the value stands in a map.
class Mapped {
  print(): string {
    return "mapped";
  }
}

function mapped(all: ReadonlyMap<string, Printed>): string {
  return all.get("one")?.print() ?? "";
}

const map = new Map([["one", new Mapped()]]);

// Answered: a function answers the value.
class Answered {
  print(): string {
    return "answered";
  }
}

function answered(make: () => Printed): string {
  return make().print();
}

const make = () => new Answered();

// Handed: one interface hands the value to another.
class Handed {
  print(): string {
    return "handed";
  }

  pages(): number {
    return 1;
  }
}

interface Paged {
  print(): string;
  pages(): number;
}

function handed(x: Paged): string {
  return literal(x).repeat(x.pages());
}

// Never is made and counted, and no type of its shape is given it.
class Never {
  readonly size = 1;

  print(): string {
    return "never";
  }
}

console.log(
  literal(new Literal()),
  partly(new Partly()),
  held(holding),
  listed(list),
  keeper(new Keeper()),
  mapped(map),
  answered(make),
  handed(new Handed()),
  new Never().size,
);
