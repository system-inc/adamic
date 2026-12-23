type F = () => number; type W = string | F | null | undefined;
const fs: (F | null)[] = [null, () => 7];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : String(x()))).join(); }
console.log(rest(...fs));
