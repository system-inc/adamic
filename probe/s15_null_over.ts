type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
type Holds = { readonly v: string | number | null; readonly k: string };
const holds: { readonly v: number; readonly k: string }[] = [{ v: 1, k: 'k' }];
const seen: Holds[] = [];
for (const one of holds) seen.push(one);
for (const one of seen) { const next: Holds = { ...one, v: null }; console.log(String(next.v) + next.k); }
