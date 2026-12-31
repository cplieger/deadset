export class Counter {
  #at = 0;
  next(): number {
    return ++this.#at;
  }
  // Only the loose script calls reset.
  reset(): void {
    this.#at = 0;
  }
  // Nothing calls peek.
  peek(): number {
    return this.#at;
  }
}
