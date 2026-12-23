type W = string | number[] | null | undefined;
class Base { readonly n: string; constructor(...all: W[]) { this.n = all.map((x) => (x === null ? 'null' : typeof x)).join(); } }
const ls: (number[] | null)[] = [null, [1]];
console.log(new Base(...ls).n);
