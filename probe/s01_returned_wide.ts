type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
function put(one: One, value: string | number): Wide { return { ...one, v: value }; }
console.log(say(put(a, 5)) + say(put(a, 'y')) + say(put(b, 5)) + say(put(b, 'y')));
