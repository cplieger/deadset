interface NumberMap extends Map<string, number> {}

class Shape {
  describe(): string {
    return `${this.name()} of ${Shape.unit()}`;
  }

  name(): string {
    return "shape";
  }

  static unit(): string {
    return "metre";
  }
}

const Held = Shape;

class Square extends Held {
  override name(): string {
    return "square";
  }

  corners(): number {
    return 4;
  }
}

function base(): typeof Shape {
  return Shape;
}

class Circle extends base() {
  override name(): string {
    return "circle";
  }

  radius(): number {
    return 1;
  }
}

type Entries = new (entries: [string, number][]) => NumberMap;
const Entries: Entries = Map;

class Ledger extends Entries {
  override set(key: string, value: number): this {
    super.set(key.trim(), value);
    return this;
  }

  average(): number {
    return 0;
  }
}

const library = { Fault: Error };

class Refusal extends library.Fault {
  override toString(): string {
    return "refused";
  }

  reason(): string {
    return "none";
  }
}

console.log(new Square().describe(), new Circle().describe(), new Ledger([["a", 1]]).size);
throw new Refusal();
