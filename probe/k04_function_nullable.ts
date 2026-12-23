type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
type Run = (() => string) | null;
type Seen = { readonly run: Run | string };
function call(one: Seen): string { return typeof one.run === 'string' ? one.run : one.run === null ? 'null' : one.run(); }
const none: Run = null;
const some: Run = () => 'ran';
console.log(call({ run: none }) + call({ run: some }) + call({ run: 'a' }));
