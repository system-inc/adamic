type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
function read<T extends { readonly inner: Wide }, K extends 'inner'>(from: T[K]): string { return String(from.v); }
console.log(read<{ readonly inner: Bare }, 'inner'>(held));
