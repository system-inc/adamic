type Wide = string | number[] | null | undefined;
function say(x: Wide): string { return x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : 'list' + String(x.length); }
const lists: (number[] | null)[] = [null, [1], null];
function maybe(on: boolean): number[] | null { return on ? [1, 2] : null; }
function start(): Wide[] { const all: Wide[] = []; all.push('a'); all.push('b'); return all; }
const all = start();
for (let i = 0; i < 3000; i++) { all.push(...lists, maybe(i % 2 === 0)); all.splice(0, 3, ...lists); }
let nulls = 0; for (const one of all) { if (one === null) nulls++; }
console.log(nulls.toString()); all.splice(3, all.length);
console.log(all.map(say).join());
