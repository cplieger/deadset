const { Queue, make } = require("./queue08.cjs");
const Single = require("./single08.cjs");
exports.go = function go(ran) { const q = new Queue(ran); q.push(1); make(ran).drain(); new Single(ran).fire(); const s = require("./inst08.cjs"); s.beat(ran); };
