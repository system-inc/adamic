type Wide = string | number[] | null | undefined;
function say(x: Wide): string { return x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : 'list' + String(x.length); }
function rest(...all: Wide[]): string { return all.map(say).join(); }
const lists: (number[] | null)[] = [null, [1], null];
function maybe(on: boolean): number[] | null { return on ? [1, 2] : null; }
class Sayer { readonly sign = '!'; rest(...all: Wide[]): string { return all.map(say).join() + this.sign; } }
console.log(new Sayer().rest(...lists, maybe(false)));
