type W = string | Map<string, number> | null | undefined;
const ms: (Map<string, number> | null)[] = [null, new Map([['a', 1]])];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : String(x.size))).join(); }
console.log(rest(...ms));
