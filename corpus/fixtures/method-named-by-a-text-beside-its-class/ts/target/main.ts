class Pages {
  home(): string {
    return "home";
  }

  about(): string {
    return "about";
  }

  archive(): string {
    return "archive";
  }
}

function log(text: string, pages: Pages): void {
  console.log(text, pages);
}

const home = Object.getOwnPropertyDescriptor(Pages.prototype, "home");
console.log(home);
log("archive", new Pages());
