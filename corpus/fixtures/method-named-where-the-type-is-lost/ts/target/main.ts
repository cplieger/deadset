// Circle goes to a function that says nothing of its parameter and calls a method by name.
class Circle {
  render(): string {
    return "circle";
  }

  area(): number {
    return 3;
  }
}

// Square keeps its type everywhere, so nobody calls its method by the name alone.
class Square {
  readonly side = 2;

  render(): string {
    return "square";
  }
}

// Factory is handed over as a value, by the shape of its static method.
class Factory {
  static make(): string {
    return "made";
  }

  static spare(): string {
    return "spare";
  }
}

function draw(shape: any): string {
  return shape.render();
}

function made(factory: { make(): string }): string {
  return factory.make();
}

console.log(draw(new Circle()), new Square().side, made(Factory));
