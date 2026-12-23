type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
function pick(which: boolean): Wide { if (which) return held; return { v: 'a' }; }
console.log(String(pick(true).v));
