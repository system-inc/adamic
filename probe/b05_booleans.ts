type W = string | boolean | null | undefined;
const bs: (boolean | null)[] = [null, true];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : String(x))).join(); }
console.log(rest(...bs));
