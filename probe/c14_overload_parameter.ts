type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
function read(one: Bare): string;
function read(one: { readonly v: string }): string;
function read(one: Wide): string { return String(one.v); }
console.log(read(held));
