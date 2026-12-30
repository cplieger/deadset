# A method that only dead code asserts for is found again

A program can turn a value into an error in one function and ask for a method with `errors.As` or a type assertion in another. The method is used only where both functions run. Since v2.0.0-dev.75 deadset kept such a method as soon as one of the two was in use, so a method that only an uncalled function asks for was no longer reported. Now both have to be in use.

## What is reported now

- `DS1101` for a method that a value keeps only through an assertion in dead code, or through a conversion in dead code. The report puts it into one component with that code, so both go in one edit.
- The same for an `Unwrap`, `Is` or `As` of a type that only dead code turns into an `error`, and for a value that only dead code hands to another package.

Evidence in a test counts as before: a method that a test asks for is used by tests.

## What to change

- Remove the methods, together with the dead code they fall with.
- Read contract version 8.10.0 where you compare it. An edge of the graph can name further declarations in `with`, which have to be live too.
