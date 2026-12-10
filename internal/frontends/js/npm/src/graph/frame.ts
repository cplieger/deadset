/**
 * The frame codec a worker sends its graph records in: a 4-byte big-endian
 * length, then that many bytes of one JSON record with its object keys sorted,
 * as contract/grammar/graph.md "Strings" states for each string's form. The
 * host's Go codec reads and writes the same bytes; both are tested against
 * internal/frontend/testdata/frames.
 */

/** The largest payload a frame may carry. */
export const MAX_FRAME = 16 << 20;

/** A name that is not UTF-8, held as its bytes. */
export interface RawBytes {
  readonly bytes: Uint8Array;
}

/** A JSON value of a record, a string in any of its three forms included. */
export type RecordValue =
  | string
  | number
  | boolean
  | null
  | RawBytes
  | readonly RecordValue[]
  | { readonly [key: string]: RecordValue };

const BASE64 = /^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/u;
const utf8 = new TextDecoder("utf-8", { fatal: true });
const encoder = new TextEncoder();

/** The frame holding `payload`. */
export function frame(payload: Uint8Array): Uint8Array {
  if (payload.length > MAX_FRAME) {
    throw new RangeError(`frame of ${String(payload.length)} bytes is larger than 16 MiB`);
  }
  const out = new Uint8Array(4 + payload.length);
  new DataView(out.buffer).setUint32(0, payload.length);
  out.set(payload, 4);
  return out;
}

/**
 * Splits a byte stream into frame payloads as its chunks arrive. Each byte is
 * copied once: into the length prefix, or into the payload buffer the prefix
 * sized after checking it.
 */
export class FrameReader {
  readonly #prefix = new Uint8Array(4);
  #prefixed = 0;
  #payload: Uint8Array | undefined;
  #filled = 0;

  /** The payloads the chunk completes, in order. */
  push(chunk: Uint8Array): Uint8Array[] {
    const payloads: Uint8Array[] = [];
    let at = 0;
    while (at < chunk.length) {
      if (this.#payload === undefined) {
        const taken = Math.min(4 - this.#prefixed, chunk.length - at);
        this.#prefix.set(chunk.subarray(at, at + taken), this.#prefixed);
        this.#prefixed += taken;
        at += taken;
        if (this.#prefixed < 4) {
          break;
        }
        const length = new DataView(this.#prefix.buffer).getUint32(0);
        if (length > MAX_FRAME) {
          throw new RangeError(`frame of ${String(length)} bytes is larger than 16 MiB`);
        }
        this.#payload = new Uint8Array(length);
        this.#filled = 0;
      }
      const taken = Math.min(this.#payload.length - this.#filled, chunk.length - at);
      this.#payload.set(chunk.subarray(at, at + taken), this.#filled);
      this.#filled += taken;
      at += taken;
      if (this.#filled < this.#payload.length) {
        break;
      }
      payloads.push(this.#payload);
      this.#payload = undefined;
      this.#prefixed = 0;
    }
    return payloads;
  }

  /** Throws when the stream ended inside a frame. */
  end(): void {
    if (this.#prefixed > 0 || this.#payload !== undefined) {
      throw new RangeError("stream ends inside a frame");
    }
  }
}

function base64(bytes: Uint8Array): string {
  return Buffer.from(bytes).toString("base64");
}

function unbase64(text: string): Uint8Array {
  if (!BASE64.test(text)) {
    throw new SyntaxError(`${JSON.stringify(text)} is not standard base64`);
  }
  return new Uint8Array(Buffer.from(text, "base64"));
}

function isUTF8(bytes: Uint8Array): boolean {
  try {
    utf8.decode(bytes);
    return true;
  } catch {
    return false;
  }
}

function utf16Units(text: string): Uint8Array {
  const out = new Uint8Array(2 * text.length);
  const view = new DataView(out.buffer);
  for (let i = 0; i < text.length; i++) {
    view.setUint16(2 * i, text.charCodeAt(i));
  }
  return out;
}

function fromUnits(bytes: Uint8Array): string {
  if (bytes.length % 2 !== 0) {
    throw new SyntaxError("utf16 holds an odd number of bytes");
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.length);
  let text = "";
  for (let i = 0; i < bytes.length; i += 2) {
    text += String.fromCharCode(view.getUint16(i));
  }
  return text;
}

function isRawBytes(value: RecordValue): value is RawBytes {
  return (
    typeof value === "object" &&
    value !== null &&
    "bytes" in value &&
    value.bytes instanceof Uint8Array
  );
}

/** JSON.stringify's string, with U+2028 and U+2029 escaped as Go escapes them. */
function quoted(text: string): string {
  return JSON.stringify(text)
    .replace(/\u2028/gu, "\\u2028")
    .replace(/\u2029/gu, "\\u2029");
}

function write(value: RecordValue): string {
  if (typeof value === "string") {
    return value.isWellFormed() ? quoted(value) : `{"utf16":"${base64(utf16Units(value))}"}`;
  }
  if (typeof value !== "object" || value === null) {
    return JSON.stringify(value);
  }
  if (isRawBytes(value)) {
    if (isUTF8(value.bytes)) {
      throw new TypeError("bytes that are valid UTF-8 are sent as text");
    }
    return `{"bytes":"${base64(value.bytes)}"}`;
  }
  if (Array.isArray(value)) {
    return `[${value.map(write).join(",")}]`;
  }
  const object = value as Readonly<Record<string, RecordValue>>;
  const members = Object.keys(object)
    .sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
    .flatMap((key) => {
      const member = object[key];
      return member === undefined ? [] : [`${quoted(key)}:${write(member)}`];
    });
  return `{${members.join(",")}}`;
}

/** The payload of one record. */
export function encodeRecord(
  record: { readonly type: string } & Record<string, RecordValue>,
): Uint8Array {
  return encoder.encode(write(record));
}

function read(value: unknown): RecordValue {
  if (typeof value === "string") {
    if (!value.isWellFormed()) {
      throw new SyntaxError("a JSON string holds a lone surrogate; it is sent as utf16");
    }
    return value;
  }
  if (typeof value !== "object" || value === null) {
    return value as RecordValue;
  }
  if (Array.isArray(value)) {
    return value.map(read);
  }
  const object = value as Record<string, unknown>;
  const keys = Object.keys(object);
  const only = keys.length === 1 ? keys[0] : undefined;
  const form = only === undefined ? undefined : object[only];
  if ((only === "utf16" || only === "bytes") && typeof form === "string") {
    const bytes = unbase64(form);
    if (only === "bytes") {
      if (isUTF8(bytes)) {
        throw new SyntaxError("a bytes form that is valid UTF-8 is sent as text");
      }
      return { bytes };
    }
    const text = fromUnits(bytes);
    if (text.isWellFormed()) {
      throw new SyntaxError("a well-formed utf16 form is sent as text");
    }
    return text;
  }
  // fromEntries defines own members, so a "__proto__" member stays data.
  return Object.fromEntries(keys.map((key) => [key, read(object[key])]));
}

/** How deeply a record nests; the deepest record type nests five levels. */
const MAX_DEPTH = 8;

/** Every number of a record is an integer below 2^31. */
const INTEGER = /^(?:0|[1-9][0-9]{0,9})$/u;

/**
 * Refuses a payload nested deeper than MAX_DEPTH, holding a number that is not an
 * integer of at most 10 digits with no sign, fraction, exponent or leading zero, or
 * naming one member twice, before JSON.parse spends work on it. The Go codec
 * (internal/frontend checkShape) applies the same depth and number rule, and its
 * decoder refuses a member named twice.
 */
function checkShape(text: string): void {
  const open: (Set<string> | undefined)[] = [];
  let key = false;
  for (let i = 0; i < text.length; i++) {
    const c = text.charAt(i);
    if (c === '"') {
      const start = i;
      for (i++; i < text.length && text.charAt(i) !== '"'; i++) {
        if (text.charAt(i) === "\\") {
          i++;
        }
      }
      const members = open.at(-1);
      if (key && members !== undefined) {
        const name = JSON.parse(text.slice(start, i + 1)) as string;
        if (members.has(name)) {
          throw new SyntaxError(`a record names the member ${JSON.stringify(name)} twice`);
        }
        members.add(name);
        key = false;
      }
    } else if (c === "{" || c === "[") {
      if (open.push(c === "{" ? new Set() : undefined) > MAX_DEPTH) {
        throw new SyntaxError(`a record nests deeper than ${String(MAX_DEPTH)}`);
      }
      key = c === "{";
    } else if (c === "}" || c === "]") {
      open.pop();
      key = false;
    } else if (c === ",") {
      key = open.at(-1) !== undefined;
    } else if (c === "-" || (c >= "0" && c <= "9")) {
      const start = i;
      while (i + 1 < text.length && "0123456789+-.eE".includes(text.charAt(i + 1))) {
        i++;
      }
      if (!INTEGER.test(text.slice(start, i + 1))) {
        throw new SyntaxError(
          `the number ${text.slice(start, i + 1).slice(0, 20)} is not an integer below 2^31`,
        );
      }
    }
  }
}

/** The record a payload holds; it must be UTF-8 JSON naming its `type`. */
export function decodeRecord(
  payload: Uint8Array,
): { readonly type: string } & Record<string, RecordValue> {
  const text = utf8.decode(payload);
  checkShape(text);
  const value = read(JSON.parse(text));
  if (typeof value !== "object" || value === null || Array.isArray(value) || isRawBytes(value)) {
    throw new SyntaxError("a record is a JSON object");
  }
  const record = value as Record<string, RecordValue>;
  if (!Object.hasOwn(record, "type") || typeof record["type"] !== "string") {
    throw new SyntaxError("a record names its type");
  }
  return record as { readonly type: string } & Record<string, RecordValue>;
}
