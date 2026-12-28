// Frames is named by a test as the type of what it decodes.
export interface Frames {
  readonly count: number;
}

// limit is read by a test.
export const limit = 5;

// Spare is referenced by nothing.
export interface Spare {
  readonly count: number;
}
