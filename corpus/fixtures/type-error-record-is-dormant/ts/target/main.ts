// deadset:ignore DS1002 -- used from the next release
function helper(): number {
  return 1;
}

// broken holds a type error.
function broken(): number {
  return helper() + missing();
}

console.log("started");
