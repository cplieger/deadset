#!/usr/bin/env node
import { mapperConnection } from "./mapper-connection.ts";
import { buildIdentity, nodeHost } from "../src/node-host.ts";
import { worker } from "../src/worker.ts";

// The compiler runs this entry as the content mapper of component files; the host runs it
// with no argument as the worker.
if (process.argv[2] === "component-mapper") {
  const connection = mapperConnection((bytes) => process.stdout.write(bytes));
  process.stdin.on("data", (chunk: Buffer) => {
    connection.receive(chunk);
  });
} else {
  process.exitCode = await worker(
    process.stdin,
    {
      write: (bytes) =>
        new Promise((done, failed) => {
          process.stdout.write(bytes, (error) => {
            if (error === null || error === undefined) {
              done();
            } else {
              failed(error);
            }
          });
        }),
      diagnose: (line) => {
        process.stderr.write(`${line}\n`);
      },
    },
    nodeHost(),
    buildIdentity(),
  );
}
