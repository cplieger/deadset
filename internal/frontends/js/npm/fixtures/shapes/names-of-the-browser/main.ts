class Own { stop(): void { console.log("RAN Own.stop"); } halt(): void { console.log("RAN Own.halt"); } close(): void { console.log("RAN Own.close"); } open(): void { console.log("RAN Own.open"); } print(): void { console.log("RAN Own.print"); } fetch(): void { console.log("RAN Own.fetch"); } focus(): void { console.log("RAN Own.focus"); } save(): void { console.log("RAN Own.save"); } }
const bag: any[] = [];
function go(): void { bag.push(new Own()); const b = bag[0]; b.stop(); b.halt(); b.close(); b.open(); b.print(); b.fetch(); b.focus(); b.save(); }
go();
