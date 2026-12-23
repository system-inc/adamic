type W = string | number | null | undefined;
const ss: (string | null)[] = [null, 'a'.repeat(3)];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : String(x))).join(); }
const out: W[] = [1]; out.push(...ss); out.unshift(...ss);
console.log(rest(...ss)); console.log(rest(...out));
