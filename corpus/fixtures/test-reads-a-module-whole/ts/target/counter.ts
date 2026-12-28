let count = 0;

// run is called by production code.
// It counts its calls.
export function run(): number {
  count += 1;
  return count;
}

// resetForTest is called by a test alone.
export function resetForTest(): void {
  count = 0;
}

// copied is read by nothing but the copy a test makes.
export function copied(): number {
  return count;
}
