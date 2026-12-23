type Wide = string | number[] | null | undefined;
function say(x: Wide): string { return x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : 'list' + String(x.length); }
function rest(...all: Wide[]): string { return all.map(say).join(); }
const lists: (number[] | null)[] = [null, [1], null];
function maybe(on: boolean): number[] | null { return on ? [1, 2] : null; }
function two(first: number[] | null, ...all: Wide[]): string { return (first === null ? 'null' : 'list') + '/' + all.map(say).join(); } console.log(two(maybe(false), ...lists));
