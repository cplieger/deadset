export async function drain(parts: AsyncIterable<string>): Promise<number> {
  let size = 0;
  let held: string | null;
  let last: string | undefined;
  for await (const part of parts) {
    held = part;
    last = part;
    size += held.length + last.length;
    held = null;
    last = undefined;
  }
  let label = "none";
  console.log(label);
  label = "done";
  return size;
}

async function* parts(): AsyncGenerator<string> {
  yield await Promise.resolve("a");
}

console.log(await drain(parts()));
