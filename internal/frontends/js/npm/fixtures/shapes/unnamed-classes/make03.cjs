const Hook = require("./hook03.cjs");
class Host { constructor() { this.a = []; } tap(h) { this.a.push(h); } call() { this.a.forEach((h) => h.fire()); } }
module.exports = (ran) => { const h = new Host(); h.tap(new Hook(ran)); h.call(); };
