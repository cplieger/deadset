export const out: string[] = [];

class Holder {
  #hidden = 1;
  shown = 2;
}

out.push(JSON.stringify(new Holder()));
