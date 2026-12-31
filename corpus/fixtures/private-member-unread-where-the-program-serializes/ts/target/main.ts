export const out: string[] = [];

class Holder {
  #hidden = 1;
  shown = 2;
  counted = 3;
}

out.push(JSON.stringify(new Holder()), String(new Holder().counted));
