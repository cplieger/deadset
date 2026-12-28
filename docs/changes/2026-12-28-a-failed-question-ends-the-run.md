# A question TypeScript fails on ends the run

deadset asks TypeScript's checker what each name stands for. When the checker failed on a question, deadset guessed what the answer could have been, kept that code and went on. A wrong guess could report code in use as dead. Now the run ends, so no finding rests on a missing answer.

## What to change

- Expect a new failure. Such a run ends with exit code 3 and one line: `run failure: unanswered-question: the type checker failed on <question> for <place> in the project <configuration> (<the checker's error>)`. It writes no report. Leave the file out of the compiler configuration where the line names one, or run the other languages alone with `--languages=go`, and report the line.
- Read contract version 8.3.0 where you compare it.

A failure of this kind is a fault of the checker, not of your code. The one deadset knows of ends no run: the checker fails on the signature it makes up for a decorator ([microsoft/TypeScript#64863](https://github.com/microsoft/TypeScript/issues/64863)).

## `with` statements

TypeScript names nothing inside the body of a `with` statement, because each name may belong to the statement's object. Such a run goes on. Every declaration that has a name or a text written in the body is kept, with everything it uses and all that is declared inside that, and so is the function around such a name. The same goes for a file or a package that a text in the body names, such as a worker's. A value stored under such a name is not judged. Before, only names counted, and the members of a named class or enum could be reported.

## What the report says

`unanswered_questions` no longer counts failed questions, since a run that has one writes no report. It lists what a run could not tell: a `package.json` it cannot read, a command that may name a file, and a name that may stand for several declarations.
