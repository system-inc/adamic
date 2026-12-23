type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
const wides = [a, b].map((one) => ({ ...one, v: 5 }));
console.log(wides.map((one) => String(one.v)).join());
