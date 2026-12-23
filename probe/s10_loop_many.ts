type One = { readonly kind: 'a'; readonly v: number } | { readonly kind: 'b'; readonly v: string };
type Wide = { readonly v: string | number };
const a: One = { kind: 'a', v: 4660 };
const b: One = { kind: 'b', v: 'x' };
const say = (one: Wide): string => String(one.v);
let state: { readonly count: number | undefined; readonly text: string | number } = { count: undefined, text: 'a' };
for (let index = 0; index < 20000; index += 1) state = { ...state, count: index, text: index % 2 === 0 ? 'even' : index };
console.log(String(state.count) + String(state.text));
