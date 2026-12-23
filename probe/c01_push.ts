type Wide = string | number[] | null | undefined;
function say(x: Wide): string { return x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : 'list' + String(x.length); }
const lists: (number[] | null)[] = [null, [1], null];
function maybe(on: boolean): number[] | null { return on ? [1, 2] : null; }
function start(): Wide[] { const all: Wide[] = []; all.push('a'); all.push('b'); return all; }
const all = start();
all.push(maybe(false), ...lists, maybe(false), 'z');
console.log(all.map(say).join());
