type O = { readonly n: number }; type W = string | O | null | undefined;
const os: (O | null)[] = [null, { n: 1 }];
function rest(...all: W[]): string { return all.map((x) => (x === null ? 'null' : x === undefined ? 'undefined' : typeof x === 'string' ? x : String(x.n))).join(); }
console.log(rest(...os));
