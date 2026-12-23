type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
function twice(one: One): Wide { const first = { ...one, v: 'p' }; return { ...first, v: 6 }; }
console.log(say(twice(a)) + say(twice(b)));
