type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
type Maybe = { readonly n: number | undefined; readonly name: string };
function put(one: Maybe, n: number | undefined): Maybe { return { ...one, n }; }
const none: { readonly n: undefined; readonly name: string } = { n: undefined, name: 'q' };
const got = put(none, 5);
console.log(String(got.n) + String(put(got, undefined).n) + got.name);
