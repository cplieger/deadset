import { ran } from "./ran.ts";
// an async iterator and stream source, sink and transformer
class Ticks04 { #n = 0; [Symbol.asyncIterator]() { ran("Ticks04.[Symbol.asyncIterator]"); return this; } async next(): Promise<{ done: boolean; value: number }> { ran("Ticks04.next"); this.#n += 1; return { done: this.#n > 2, value: this.#n }; } }
class Source04 { pull(c: ReadableStreamDefaultController<string>): void { ran("Source04.pull"); c.enqueue("a"); c.close(); } }
class Upper04 { transform(chunk: string, c: TransformStreamDefaultController<string>): void { ran("Upper04.transform"); c.enqueue(chunk.toUpperCase()); } flush(): void { ran("Upper04.flush"); } }
class Sink04 { write(chunk: string): void { ran("Sink04.write"); void chunk; } }
export async function run(): Promise<void> { for await (const t of new Ticks04()) { void t; } await new ReadableStream(new Source04()).pipeThrough(new TransformStream(new Upper04())).pipeTo(new WritableStream(new Sink04())); }
