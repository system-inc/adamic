type W = string | number | null | undefined;
const ns: (number | null)[] = [null, 4660];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : String(x))).join(); }
console.log(rest(...ns));
