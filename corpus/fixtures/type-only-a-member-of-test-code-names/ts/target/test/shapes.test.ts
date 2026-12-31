import { show } from "../src/main.ts";

type Inner = { x?: string };
type Middle = { a: Inner; b: Inner };
type Outer = { a: Middle; b: Middle };
type Spare = { y: number };

const made = (): Outer => ({}) as Outer;
show(made());
