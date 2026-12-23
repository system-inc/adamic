type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
const flag: boolean = a.kind === 'a';
const next: Wide = flag ? { ...a, v: 5 } : { ...b, v: 'y' };
console.log(say(next));
