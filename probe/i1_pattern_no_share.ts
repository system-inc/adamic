type Wide = { readonly v: string | number };
const wides = new Map<string, Wide>();
wides.set('a', { v: 4660 });
const got = wides.get('a') ?? { v: 'none' };
const { v } = got;
console.log(String(v));
