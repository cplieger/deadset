export const out: string[] = [];

class Asserted {
  first = 1;
  second = 2;
}

void Promise.resolve(new Asserted() as object).then((value) => {
  out.push(JSON.stringify(value));
});
