// A CommonJS module that assigns its whole value, typed by `export =` under another name.
class Panels {
  show() {
    return 1;
  }

  hide() {
    return 2;
  }
}

module.exports = Panels;
