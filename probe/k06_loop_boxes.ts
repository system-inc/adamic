type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
let last: readonly number[] | string | null = 'start';
for (let index = 0; index < 1000; index += 1) { const own: readonly number[] | null = index % 2 === 0 ? null : [index]; last = own; }
console.log(last === null ? 'null' : typeof last === 'string' ? last : String(last.length));
