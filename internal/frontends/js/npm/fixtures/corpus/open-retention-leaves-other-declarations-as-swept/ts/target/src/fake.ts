export class FakeContext {
  state = "running";
  closed = 0;
  close(): void {
    this.closed += 1;
  }
}
