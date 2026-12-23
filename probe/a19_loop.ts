type Wide = string | number[] | null | undefined;
function say(x: Wide): string { return x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : 'list' + String(x.length); }
function rest(...all: Wide[]): string { return all.map(say).join(); }
const lists: (number[] | null)[] = [null, [1], null];
function maybe(on: boolean): number[] | null { return on ? [1, 2] : null; }
let total = 0; for (let i = 0; i < 5000; i++) { const all: Wide[] = []; all.push(...lists, maybe(i % 2 === 0)); all.unshift(...lists); total += all.filter((x) => x === null).length; } console.log(total.toString());
