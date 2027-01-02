import { Box, make } from "./index.ts";

declare function same<T>(value: T): void;

// The type of an exported constant has to have a name.
export const named = make(1);

const assigned: { value: number } = make(2);

type Resolved = ReturnType<typeof make>;

export const compared = make(3);

same<{ value: number }>(compared);

export const box: Box = new Box();
