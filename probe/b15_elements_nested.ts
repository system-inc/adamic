type W = string | (number[] | null)[] | null | undefined;
const ls: ((number[] | null)[] | null)[] = [null, [null, [1]]];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : x.map((y) => (y === null ? 'null' : 'list')).join('+'))).join(); }
console.log(rest(...ls));
