# An out-of-date note says what to do

A finding about a suppression that no longer matches anything (`DS9003`) named the note, but did not say that the note has to go and not the code.

## What is different

The message now starts with the step to take:

- `remove the inline directive for DS1001 on ...`, where nothing is wrong with the declaration any more.
- `correct the inline directive for DS1001 on ...`, where the declaration has a finding under another code. The message ends with that code.

## What to change

- Adapt a script that reads the text of this message. The code, the place and the exit code are the same.
- Read contract version 8.21.0 where you compare it.
