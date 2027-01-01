class Fault extends Error {
  code(): number {
    return 1;
  }

  override toString(): string {
    return "fault";
  }

  detail(): string {
    return "nothing reads it";
  }
}

class Table extends Map<string, number> {
  override get(key: string): number | undefined {
    return super.get(key) ?? 0;
  }

  total(): number {
    return [...this.values()].reduce((sum, one) => sum + one, 0);
  }

  average(): number {
    return this.total() / this.size;
  }
}

const fault = new Fault("x");
const table = new Table([["a", fault.code()]]);
if (table.total() > 1) {
  throw fault;
}
