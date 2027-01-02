export function make<T>(value: T): { value: T } {
  return { value };
}

export class Box {
  used(): number {
    return 1;
  }
  unread(): number {
    return 2;
  }
}

console.log(make(new Box().used()).value);
