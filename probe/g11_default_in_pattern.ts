type Wide = { readonly v: string | number };
const held: { readonly v: number } = { v: 4660 };
const wides = new Map<string, Wide>();
wides.set('a', held);
const got = wides.get('a') ?? { v: 'none' };
const { v = 'none' } = got;
console.log(String(v));
