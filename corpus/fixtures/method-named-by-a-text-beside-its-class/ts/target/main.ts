class Pages {
  home(): string {
    return "home";
  }

  about(): string {
    return "about";
  }
}

const home = Object.getOwnPropertyDescriptor(Pages.prototype, "home");
console.log(home, "about", new Pages());
