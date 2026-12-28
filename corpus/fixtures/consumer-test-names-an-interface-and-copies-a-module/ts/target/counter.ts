let count = 0;

// run is called by production code.
// It counts its calls.
export function run(): number {
  count += 1;
  return count;
}

// copied is read by nothing but the copy the consumer's test makes.
export function copied(): number {
  return count;
}
