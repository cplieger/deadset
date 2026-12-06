export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

void new Promise<object>((resolve) => resolve(new Sent())).then((value) => {
  out.push(JSON.stringify(value));
});
