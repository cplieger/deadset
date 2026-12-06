export const out: string[] = [];

class Sent {
  first = 1;
  second = 2;
}

const wrapper = {
  toJSON(): object {
    return new Sent();
  },
};
out.push(JSON.stringify(wrapper));
