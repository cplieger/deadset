# A value is followed to the package that reads it

A program often keeps a value in an interface of its own before it hands it to another package. `func show(v any) { fmt.Println(v) }` is the shortest case. deadset lost sight of such a value at many places: it did not see that `fmt` gets it, and reported the `String` method and the fields as certainly dead. Now it follows the value.

## What is no longer reported

- `String`, `Format`, `GoString` and the fields of a value that the program prints, and the fields and the encoding methods of one it encodes, whatever the value went through on the way: a parameter, a variadic one too, the map or list a method is called on, a result, a field, a map, a slice, a channel, a pointer, a loop, a type switch, a type assertion, a function value, `sync.Map`, `atomic.Value`, a context or a generic function. That holds as well where the program writes the value into a map or a slice under one name and prints it under another.
- What an interface-typed field of a printed struct holds, and the field itself.
- `LogValue` and `Format` of an error. Any package may print or log an error it gets.
- `Error` and `String` of a value given to `panic`.
- `Value` and `Scan` of a value that a function of the program passes on to `database/sql`, and in the same way each method that another package looks for with a type assertion.
- `Is`, `As` and `Unwrap`, and the methods an `errors.As` of the program looks for, of a value that `fmt.Errorf` wraps with `%w`.
- The same on a type that only a type parameter hands over, as in `func show[T any](v T)`.

## What is reported now

- A method that only a pointer has, where the program prints or hands over the value itself. `fmt` cannot call it there, so the program prints without it.
- `String` of an error where nothing else calls it. Whoever prints an error calls `Error`.
- A member that only a dead function prints or encodes out of an interface value it takes.
- What a function parameter is called with, where every function the program passes for it is known and none of them reads the value.
- A member that only a test uses, where the test puts the value into a variable or a field that the program prints or encodes.

## What to change

- Remove the exceptions for such members. deadset names each one that is no longer needed.
- Read contract version 8.9.0 where you compare it.
