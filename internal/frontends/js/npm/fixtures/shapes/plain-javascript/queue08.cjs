class Queue { constructor(ran) { this.ran = ran; } push(x) { this.ran("Queue.push"); return x; } drain() { this.ran("Queue.drain"); } }
function make(ran) { return new Queue(ran); }
module.exports = { Queue, make };
