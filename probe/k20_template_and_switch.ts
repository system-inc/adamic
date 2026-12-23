type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
function name(value: readonly number[] | string | null): string { switch (value) { case null: return 'null'; case 'a': return 'a'; default: return 'other'; } }
console.log(name(held.v) + name('a') + name(full.v));
