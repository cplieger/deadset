function leaf(): number {
  return 1;
}

function make(): number {
  return 2;
}

class Payload {
  spare = make();
  get wire(): number {
    return leaf();
  }
}

export const payload = new Payload();
