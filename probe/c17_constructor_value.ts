type Wide = { readonly v: string | number };
type Bare = { readonly v: number };
const held: Bare = { v: 4660 };
const list: readonly Bare[] = [{ v: 4660 }, { v: 2 }];
const show = (one: Wide): string => String(one.v);
class Count { readonly v: number = 4660; }
function build(maker: new () => Wide): string { return String(new maker().v); }
console.log(build(Count));
