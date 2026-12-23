type A = { readonly n: number }; type B = { readonly s: string };
const as_: (A | null)[] = [null, { n: 1 }];
function rest(...all: (A | B | null)[]): string { return all.map((x) => (x === null ? 'null' : 'n' in x ? String(x.n) : x.s)).join(); }
console.log(rest(...as_));
