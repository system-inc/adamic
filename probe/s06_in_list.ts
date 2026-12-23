type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
const wides: readonly Wide[] = [{ ...a, v: 5 }, { ...b, v: 'y' }, { ...a, v: 'z' }];
console.log(wides.map(say).join());
