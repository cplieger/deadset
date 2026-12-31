# A configuration that repeats another is not read twice

Many packages have a `tsconfig.build.json` beside their `tsconfig.json`. It lists the same files without the tests and writes them to another folder. deadset read each of the two in full, although the second tells it nothing new.

## What is different

- deadset leaves out a configuration that it found by itself when another one lists all of its files under the same options. Options that only say what the compiler writes, such as `outDir` and `declaration`, do not count.
- It still reads the smaller one when the larger one cannot be built.
- The findings are the same. The report lists only the configurations that were read.

## What to change

- Name a configuration in `analysis.configurations` if you want it read in any case.
- Read contract version 8.20.0 where you compare it.
