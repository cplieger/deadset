# Methods that another package calls on a value stay

A program often keeps a value in an interface of its own before it hands it to another package. `func show(v any) { fmt.Println(v) }` is the shortest case. deadset looked only at the place where the value became an interface value. It did not see that `fmt` gets it later, and reported the `String` method as certainly dead.

## What is no longer reported

- `String`, `Format` and `GoString` of a value that a function of the program prints, whatever it went through on the way: a parameter of type `any`, a map, a channel, a field or a function value.
- `LogValue` of an error, and `Format` of an error. Any package may print or log an error it gets.
- `Error` and `String` of a value given to `panic`.
- `Value` and `Scan` of a value that a function of the program passes on to `database/sql`, and in the same way each method that another package looks for with a type assertion.
- `Is`, `As` and `Unwrap`, and the methods an `errors.As` of the program looks for, of a value that `fmt.Errorf` wraps with `%w`.
- The methods above on a type that only a type parameter hands over, as in `func show[T any](v T)`.

## What is reported now

- A method that only a pointer has, where the program hands over the value itself. `fmt` cannot call it there, so the program prints without it.

## What to change

- Remove the exceptions for such methods. deadset names each one that is no longer needed.
- Read contract version 8.9.0 where you compare it.
