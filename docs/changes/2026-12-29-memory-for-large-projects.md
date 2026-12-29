# Large TypeScript projects run to the end

Node.js stops a program at about 4 GB of its own memory, whatever the machine has. deadset's worker for TypeScript and JavaScript reached that on large projects, and the run ended without a report. Now it needs less memory and may use more of it.

## What to change

- Run the worker on Node.js 24.11 or later. Before, 24.0 was enough. The limit below is an option of that version.
- Set `NODE_OPTIONS=--max-old-space-size=<megabytes>` where other programs on the machine need the memory. Without it, the worker may fill half of what the machine or the container has. The TypeScript compiler it starts and the host need some of the rest.
- Expect the class `memory-exhausted` where the worker fills its share. Before, such a run ended with `aborted`. The exit code stays 3, and the line names what helps: a machine with more memory, a narrower scope or a larger share. Where the system ends the worker because the machine has no memory left, the line says that this may be the cause.
- Read contract version 8.6.0 where you compare it.

## What needs less

- A generic type that contains itself with a new argument at each step was read step by step up to a limit. It is read once now.
- Members that thousands of values reach on the way to `JSON.stringify` were noted once for each pair of member and place. They are noted once for each member, with all places.
- Classes that many types reach were listed anew for each type. Types that reach the same classes share one list.

The findings are the same.
