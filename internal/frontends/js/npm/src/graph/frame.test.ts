import { readdirSync, readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { fixture } from "../../__test-helpers__/fixtures.ts";
import { decodeRecord, encodeRecord, frame, FrameReader, MAX_FRAME } from "./frame.ts";

const goldens = readdirSync(fixture("frames"))
  .filter((name) => name.endsWith(".frame"))
  .sort();

function payloadOf(name: string): Uint8Array {
  const reader = new FrameReader();
  const payloads = reader.push(new Uint8Array(readFileSync(fixture("frames", name))));
  reader.end();
  expect(payloads).toHaveLength(1);
  return payloads[0] ?? new Uint8Array(0);
}

describe("the shared golden frames", () => {
  it("holds one frame per record type", () => {
    expect(goldens.length).toBeGreaterThanOrEqual(16);
  });

  it.each(goldens)("%s decodes and encodes back byte for byte", (name) => {
    const bytes = new Uint8Array(readFileSync(fixture("frames", name)));
    expect(frame(encodeRecord(decodeRecord(payloadOf(name))))).toEqual(bytes);
  });

  it("keeps a lone surrogate as a JS string and raw bytes as bytes", () => {
    const utf16 = decodeRecord(payloadOf("names-utf16.frame"))["strings"];
    expect(utf16).toEqual(["a\ud800", "\udc00b", "pair \u{1F600} kept"]);
    const raw = decodeRecord(payloadOf("names-bytes.frame"))["strings"];
    expect(raw).toEqual([
      { bytes: new Uint8Array([0xff]) },
      { bytes: new Uint8Array([0x67, 0x6f, 0x2f, 0x5c, 0xfe]) },
    ]);
  });
});

describe("decodeRecord", () => {
  it.each([
    ["a lone surrogate as text", String.raw`{"type":"names","strings":["a\ud800"]}`],
    ["a well-formed utf16 form", `{"type":"names","strings":[{"utf16":"AGE="}]}`],
    ["a bytes form that is UTF-8", `{"type":"names","strings":[{"bytes":"YQ=="}]}`],
    ["a form that is not base64", `{"type":"names","strings":[{"bytes":"!!"}]}`],
    ["a record with no type", `{"first":0}`],
    ["a value that is not an object", `[]`],
    ["a member named twice", `{"type":"end","type":"end"}`],
    ["a member named twice under two spellings", String.raw`{"type":"end","\u0074ype":"end"}`],
    ["a type only its prototype names", `{"__proto__":{"type":"end"}}`],
    ["a payload nested past the bound", `{"type":"names","strings":[[[[[[[["a"]]]]]]]]}`],
    ["a number with a fraction", `{"type":"names","first":0.0}`],
    ["a number with an exponent", `{"type":"names","first":0e0}`],
    ["a number with a leading zero", `{"type":"names","first":01}`],
    ["a number of 11 digits", `{"type":"names","first":10000000000}`],
  ])("refuses %s", (_name, payload) => {
    expect(() => decodeRecord(new TextEncoder().encode(payload))).toThrow();
  });

  it("refuses a payload that is not UTF-8", () => {
    expect(() => decodeRecord(new Uint8Array([0x22, 0xff, 0x22]))).toThrow();
  });
});

describe("encodeRecord", () => {
  it("sorts keys, writes each string form and escapes U+2028 as Go does", () => {
    const payload = encodeRecord({
      type: "names",
      first: 0,
      strings: ["x\u2028", "\udfff", { bytes: new Uint8Array([0x80]) }],
    });
    expect(new TextDecoder().decode(payload)).toBe(
      String.raw`{"first":0,"strings":["x\u2028",{"utf16":"3/8="},{"bytes":"gA=="}],"type":"names"}`,
    );
  });

  it("refuses bytes that are valid UTF-8", () => {
    expect(() =>
      encodeRecord({ type: "names", strings: [{ bytes: new Uint8Array([0x61]) }] }),
    ).toThrow();
  });
});

describe("frames", () => {
  it("reads frames split across chunks and refuses a stream that ends inside one", () => {
    const one = frame(new TextEncoder().encode(`{"type":"end"}`));
    const two = new Uint8Array([...one, ...one]);
    const reader = new FrameReader();
    expect([
      ...reader.push(two.slice(0, 3)),
      ...reader.push(two.slice(3, 20)),
      ...reader.push(two.slice(20)),
    ]).toHaveLength(2);
    reader.end();
    const short = new FrameReader();
    short.push(one.slice(0, 6));
    expect(() => {
      short.end();
    }).toThrow();
  });

  it("reads every golden frame pushed one byte at a time", () => {
    for (const name of goldens) {
      const bytes = new Uint8Array(readFileSync(fixture("frames", name)));
      const reader = new FrameReader();
      const payloads = [...bytes].flatMap((byte) => reader.push(new Uint8Array([byte])));
      reader.end();
      expect(payloads).toEqual([bytes.subarray(4)]);
    }
  });

  it("reads an empty payload as soon as its prefix arrives", () => {
    expect(new FrameReader().push(new Uint8Array(4))).toEqual([new Uint8Array(0)]);
  });

  it("refuses a frame larger than 16 MiB, writing or reading", () => {
    expect(() => frame(new Uint8Array(MAX_FRAME + 1))).toThrow(RangeError);
    expect(() => new FrameReader().push(new Uint8Array([0x01, 0x00, 0x00, 0x01]))).toThrow(
      RangeError,
    );
    expect(frame(new Uint8Array(MAX_FRAME))).toHaveLength(MAX_FRAME + 4);
  });
});
